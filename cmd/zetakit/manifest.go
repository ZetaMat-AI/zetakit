package main

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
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
	lockPath        = "zetakit.lock"
	templateVersion = "1.5.0"
	schemaVersion   = 2
)

type moduleConfig struct {
	Port    int      `yaml:"port"`
	Clients []string `yaml:"clients,omitempty"`
}

type modules map[string]moduleConfig

// Keep the creation order of the standard sequential ports in the project file.
func (mods modules) MarshalYAML() (any, error) {
	names := slices.SortedFunc(maps.Keys(mods), func(a, b string) int {
		return cmp.Compare(mods[a].Port, mods[b].Port)
	})
	node := &yaml.Node{Kind: yaml.MappingNode}
	for _, name := range names {
		var value yaml.Node
		if err := value.Encode(mods[name]); err != nil {
			return nil, err
		}
		key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}
		node.Content = append(node.Content, key, &value)
	}
	return node, nil
}

type projectConfig struct {
	Schema  int     `yaml:"version"`
	Modules modules `yaml:"modules"`
}

type generationLock struct {
	Template string            `yaml:"template_version"`
	Baseline map[string]string `yaml:"baseline"`
}

type manifest struct {
	projectConfig
	generationLock
}

func newManifest() manifest {
	return manifest{
		projectConfig:  projectConfig{Schema: schemaVersion, Modules: map[string]moduleConfig{}},
		generationLock: generationLock{Template: templateVersion, Baseline: map[string]string{}},
	}
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func (m manifest) track(files fileset) {
	for name, data := range files {
		if name == manifestPath || name == lockPath || name == "go.mod" || name == "go.sum" || strings.HasPrefix(name, "gen/go/") || strings.HasSuffix(name, ".gitkeep") {
			continue
		}
		m.Baseline[name] = digest(data)
	}
}

var moduleName = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z][a-z0-9]*)*$`)
var methodName = regexp.MustCompile(`^[A-Z][A-Za-z0-9_]*$`)

func decodeFile(path string, data []byte, dst any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s: expected a single YAML document", path)
	}
	return nil
}

func loadManifest(root *os.Root, p project) (manifest, fileset, error) {
	var m manifest
	data, err := root.ReadFile(manifestPath)
	if err != nil {
		return m, nil, err
	}
	before := fileset{manifestPath: data}
	lock, err := root.ReadFile(lockPath)
	switch {
	case err == nil:
		before[lockPath] = lock
		if err := decodeFile(manifestPath, data, &m.projectConfig); err != nil {
			return m, nil, err
		}
		if err := decodeFile(lockPath, lock, &m.generationLock); err != nil {
			return m, nil, err
		}
	case errors.Is(err, os.ErrNotExist):
		if err := m.loadCombined(data); err != nil {
			return m, nil, err
		}
	default:
		return m, nil, err
	}
	return m, before, m.validate(p)
}

// Templates before 1.4.0 instructed projects to ignore test sources.
func (m manifest) ignoredTestSources() bool {
	return m.Schema == schemaVersion && (m.Template == "1.2.0" || m.Template == "1.3.0")
}

// Older split locks remain usable until their owners review the upgrade patch.
func (m manifest) compatibleSplitTemplate() bool {
	return m.ignoredTestSources() || (m.Schema == schemaVersion && m.Template == "1.4.0")
}

func (m manifest) validate(p project) error {
	current := (m.Schema == schemaVersion && m.Template == templateVersion) || m.compatibleSplitTemplate()
	legacy := m.Schema == 1 && (m.Template == "1.0.0" || m.Template == "1.1.0")
	if !current && !legacy {
		return fmt.Errorf("unsupported schema %d or template %q, review migration manually", m.Schema, m.Template)
	}
	if m.Modules == nil || !slices.Equal(slices.Sorted(maps.Keys(m.Modules)), p.Names) {
		return errors.New("zetakit.yaml does not match module registry")
	}
	ports := map[int]string{}
	for name, module := range m.Modules {
		if !moduleName.MatchString(name) || reserved(name) || module.Port <= 0 || module.Port > 65535 {
			return fmt.Errorf("invalid module %q or port", name)
		}
		if other, ok := ports[module.Port]; ok {
			return fmt.Errorf("modules %s and %s share port %d", other, name, module.Port)
		}
		ports[module.Port] = name
	}
	if len(m.Baseline) == 0 {
		return errors.New("missing file baseline in zetakit.lock")
	}
	for path, hash := range m.Baseline {
		if !fs.ValidPath(path) || path == manifestPath || path == lockPath || strings.ContainsAny(path, "\r\n\\") {
			return fmt.Errorf("invalid baseline path %q", path)
		}
		if _, err := hex.DecodeString(hash); len(hash) != 2*sha256.Size || err != nil {
			return fmt.Errorf("invalid SHA-256 baseline for %s", path)
		}
	}
	return m.validateGraph()
}

func (m manifest) requireCurrent(before fileset) error {
	if m.compatibleSplitTemplate() && before[lockPath] != nil {
		return nil
	}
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
		for _, dep := range m.Modules[name].Clients {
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
	for name := range m.Modules {
		if err := visit(name); err != nil {
			return err
		}
	}
	return nil
}

func (m manifest) changes(before fileset, files fileset, updates []update) ([]update, error) {
	m.track(files)
	for _, u := range updates {
		if m.Baseline[u.path] == digest(u.before) {
			m.Baseline[u.path] = digest(u.after)
		}
	}
	after, err := m.encode(before)
	if err != nil {
		return nil, err
	}
	for _, path := range []string{manifestPath, lockPath} {
		old, exists := before[path]
		switch {
		case !exists:
			files[path] = after[path]
		case !bytes.Equal(old, after[path]):
			updates = append(updates, update{path, old, after[path]})
		}
	}
	return updates, nil
}

func encodeYAML(value any) ([]byte, error) {
	var body bytes.Buffer
	enc := yaml.NewEncoder(&body)
	enc.SetIndent(2)
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return body.Bytes(), nil
}

// Keep the developer's YAML byte-for-byte when only generated content changed.
func (m manifest) encode(before fileset) (fileset, error) {
	lock, err := encodeYAML(m.generationLock)
	if err != nil {
		return nil, err
	}
	config := before[manifestPath]
	var previous projectConfig
	if before[lockPath] != nil {
		if err := decodeFile(manifestPath, config, &previous); err != nil {
			return nil, err
		}
	}
	if previous.Schema != m.Schema || !maps.EqualFunc(previous.Modules, m.Modules, func(a, b moduleConfig) bool {
		return a.Port == b.Port && slices.Equal(a.Clients, b.Clients)
	}) {
		config, err = encodeYAML(m.projectConfig)
		if err != nil {
			return nil, err
		}
	}
	return fileset{manifestPath: config, lockPath: lock}, nil
}

func (m manifest) initialize(files fileset) error {
	m.track(files)
	metadata, err := m.encode(nil)
	if err != nil {
		return err
	}
	maps.Copy(files, metadata)
	return nil
}
