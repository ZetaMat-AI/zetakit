package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	manifestPath    = "zetakit.yaml"
	templateVersion = "1.2.0"
	schemaVersion   = 2
)

type manifest struct {
	Schema   int                 `yaml:"version"`
	Template string              `yaml:"template_version"`
	Local    bool                `yaml:"local,omitempty"`
	Modules  map[string]int      `yaml:"modules"`
	Clients  map[string][]string `yaml:"clients"`
	Baseline map[string]string   `yaml:"baseline"`
}

func newManifest(p project) manifest {
	return manifest{Schema: schemaVersion, Template: templateVersion, Local: p.Local, Modules: map[string]int{}, Clients: map[string][]string{}, Baseline: map[string]string{}}
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func (m manifest) track(files fileset) {
	for name, data := range files {
		if name == manifestPath || name == "go.mod" || name == "go.sum" || strings.HasPrefix(name, "gen/go/") || strings.HasSuffix(name, ".gitkeep") {
			continue
		}
		m.Baseline[name] = digest(data)
	}
}

var moduleName = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z][a-z0-9]*)*$`)
var methodName = regexp.MustCompile(`^[A-Z][A-Za-z0-9_]*$`)

func loadManifest(root *os.Root, p project) (manifest, []byte, error) {
	var m manifest
	b, err := root.ReadFile(manifestPath)
	if err != nil {
		return m, nil, fmt.Errorf("missing zetakit.yaml: run zetakit doctor for migration instructions: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var header struct{ Version int }
	if err := yaml.Unmarshal(b, &header); err != nil {
		return m, nil, err
	}
	if header.Version == 1 {
		// Legacy method lists are read only to prepare a migration patch.
		var old struct {
			Schema   int    `yaml:"version"`
			Template string `yaml:"template_version"`
			Local    bool
			Modules  map[string]int
			Clients  map[string]map[string][]struct {
				RPC    string
				Manual bool
			}
			Baseline map[string]string
		}
		if err := dec.Decode(&old); err != nil {
			return m, nil, err
		}
		m = manifest{Schema: old.Schema, Template: old.Template, Local: old.Local, Modules: old.Modules, Clients: map[string][]string{}, Baseline: old.Baseline}
		for caller, targets := range old.Clients {
			m.Clients[caller] = slices.Sorted(maps.Keys(targets))
		}
	} else if err := dec.Decode(&m); err != nil {
		return m, nil, err
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return m, nil, errors.New("expected a single manifest")
	}
	current := m.Schema == schemaVersion && m.Template == templateVersion
	legacy := m.Schema == 1 && (m.Template == "1.0.0" || m.Template == "1.1.0")
	if !current && !legacy {
		return m, nil, fmt.Errorf("unsupported schema %d or template %q, review migration manually", m.Schema, m.Template)
	}
	if m.Baseline == nil || m.Modules == nil || m.Clients == nil || !slices.Equal(slices.Sorted(maps.Keys(m.Modules)), p.Names) {
		return m, nil, errors.New("zetakit.yaml does not match module registry")
	}
	for name, port := range m.Modules {
		if !moduleName.MatchString(name) || reserved(name) || port <= 0 || port > 65535 {
			return m, nil, fmt.Errorf("invalid module %q or port", name)
		}
	}
	for path := range m.Baseline {
		if !fs.ValidPath(path) || strings.ContainsAny(path, "\r\n\\") {
			return m, nil, errors.New("invalid baseline path")
		}
	}
	return m, b, m.validateGraph()
}

func (m manifest) requireCurrent() error {
	if m.Template != templateVersion {
		return fmt.Errorf("template %s needs migration to %s, run zetakit upgrade --dry-run", m.Template, templateVersion)
	}
	return nil
}

func (m manifest) validateGraph() error {
	active, done := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(name string) error {
		if _, ok := m.Modules[name]; !ok {
			return fmt.Errorf("unknown module %q", name)
		}
		if active[name] {
			return fmt.Errorf("client dependency cycle at %s", name)
		}
		if done[name] {
			return nil
		}
		active[name] = true
		seen := map[string]bool{}
		for _, dep := range m.Clients[name] {
			if seen[dep] {
				return fmt.Errorf("repeated dependency %s -> %s", name, dep)
			}
			seen[dep] = true
			if err := visit(dep); err != nil {
				return fmt.Errorf("%s -> %w", name, err)
			}
		}
		delete(active, name)
		done[name] = true
		return nil
	}
	for name := range m.Clients {
		if err := visit(name); err != nil {
			return err
		}
	}
	return nil
}

func (m manifest) changes(before []byte, files fileset, updates []update) ([]update, error) {
	m.track(files)
	for _, u := range updates {
		if m.Baseline[u.path] == digest(u.before) {
			m.Baseline[u.path] = digest(u.after)
		}
	}
	after, err := yaml.Marshal(m)
	if err != nil {
		return nil, err
	}
	return append(updates, update{manifestPath, before, after}), nil
}
