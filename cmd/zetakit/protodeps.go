package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
)

const (
	bufLock  = "buf.lock"
	protoDir = "api/third_party/"
)

// Resolve the entire lock even before the first business RPC imports it.
// Buf verifies the digests and reports the local path of each cached source.
func lockedProtos(lock []byte) (fileset, error) {
	var pins struct {
		Version string
		Deps    []struct{ Name, Commit, Digest string }
	}
	if err := decodeFile(bufLock, lock, &pins); err != nil {
		return nil, err
	}
	if pins.Version != "v2" {
		return nil, errors.New("expected a v2 buf.lock")
	}
	modules := make(map[string]string, len(pins.Deps))
	for _, dep := range pins.Deps {
		if dep.Name == "" || dep.Commit == "" || dep.Digest == "" || modules[dep.Name] != "" {
			return nil, fmt.Errorf("invalid or repeated dependency %q in buf.lock", dep.Name)
		}
		modules[dep.Name] = dep.Commit
	}
	tmp, err := os.MkdirTemp("", "zetakit-proto-deps-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	// Buf requires a non-empty input module. Isolate it from the project's
	// sources so a broken or missing import cannot prevent dependency repair.
	if err := writeNew(tmp, fileset{
		bufLock:       lock,
		"buf.yaml":    []byte("version: v2\n"),
		"input.proto": []byte("syntax = \"proto3\";\n"),
	}, nil); err != nil {
		return nil, err
	}
	cmd := exec.Command("buf", "ls-files", "--include-importable", "--format=json")
	cmd.Dir, cmd.Stderr = tmp, os.Stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("resolve buf.lock: %w", err)
	}
	return readProtoDeps(bytes.NewReader(data), modules)
}

func readProtoDeps(r io.Reader, modules map[string]string) (fileset, error) {
	missing := maps.Clone(modules)
	dec := json.NewDecoder(r)
	files := fileset{}
	for {
		var src struct {
			Path, Module, Commit string
			Import               string `json:"import_path"`
			External             bool   `json:"is_import"`
		}
		err := dec.Decode(&src)
		if errors.Is(err, io.EOF) {
			if len(missing) != 0 {
				return nil, fmt.Errorf("Buf did not resolve locked dependencies: %v", slices.Sorted(maps.Keys(missing)))
			}
			return files, nil
		}
		if err != nil {
			return nil, fmt.Errorf("buf ls-files: %w", err)
		}
		// Well-known google/protobuf types have no BSR module or commit.
		if !src.External || src.Module == "" {
			continue
		}
		if src.Commit == "" || modules[src.Module] != src.Commit {
			return nil, fmt.Errorf("unexpected Buf dependency %s:%s", src.Module, src.Commit)
		}
		delete(missing, src.Module)
		if !fs.ValidPath(src.Import) || !strings.HasSuffix(src.Import, ".proto") || strings.ContainsAny(src.Import, "\\\r\n") {
			return nil, fmt.Errorf("invalid locked Proto import %q", src.Import)
		}
		path := protoDir + src.Import
		if _, exists := files[path]; exists {
			return nil, fmt.Errorf("ambiguous Proto import %q", src.Import)
		}
		body, err := os.ReadFile(src.Path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", src.Import, err)
		}
		files[path] = body
	}
}

func syncProtoDeps(dir string, dry bool) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	release, err := lockProject(root, dry)
	if err != nil {
		return err
	}
	defer release()
	_, m, before, err := inspect(dir)
	if err != nil {
		return err
	}
	if err := m.requireCurrent(before); err != nil {
		return err
	}
	lock, err := root.ReadFile(bufLock)
	if err != nil {
		return err
	}
	deps, err := lockedProtos(lock)
	if err != nil {
		return err
	}
	files, updates, err := planProtoDeps(root, m, deps)
	if err != nil {
		return err
	}
	updates, err = m.changes(before, files, updates)
	if err != nil {
		return err
	}
	if err := applyPlan(dir, root, files, updates, dry, false); err != nil {
		return err
	}
	if !dry {
		fmt.Printf("Synced %d locked Proto files in %s\n", len(deps), protoDir)
	}
	return nil
}

// Only retire files previously exported by this CLI. Other files in the
// third-party directory are project-owned and must survive dependency updates.
func planProtoDeps(root *os.Root, m manifest, deps fileset) (fileset, []update, error) {
	paths := maps.Clone(deps)
	for path := range m.Baseline {
		if _, wanted := deps[path]; wanted || !strings.HasPrefix(path, protoDir) || !strings.HasSuffix(path, ".proto") {
			continue
		}
		paths[path] = nil
	}
	files := fileset{}
	var updates []update
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		next, wanted := deps[path]
		old, err := root.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			if wanted {
				files[path] = next
			} else {
				delete(m.Baseline, path)
			}
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if wanted && bytes.Equal(old, next) {
			// An identical untracked copy belongs to its original owner.
			if _, owned := m.Baseline[path]; owned {
				m.Baseline[path] = digest(next)
			}
			continue
		}
		if m.Baseline[path] != digest(old) {
			return nil, nil, fmt.Errorf("%s is untracked or modified, refusing to overwrite", path)
		}
		if !wanted {
			delete(m.Baseline, path)
		}
		updates = append(updates, update{path, old, next})
	}
	return files, updates, nil
}
