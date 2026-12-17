package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

type update struct {
	path string
	// A nil after retires a managed file. A nil before restores it during rollback.
	before, after []byte
}

// bindings updates only the two generated registries and the insertion points
// in the YAML profiles. Port assignment follows creation order, not name order.
func (p project) bindings(root *os.Root) ([]update, error) {
	next := p
	next.Names = append(slices.Clone(p.Names), p.Name)
	slices.Sort(next.Names)
	var result []update
	for _, path := range []string{registry, gatewayRegistry} {
		file := "templates/project/" + path + ".tmpl"
		old, err := p.execute(file)
		if err != nil {
			return nil, err
		}
		data, err := root.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(old, data) {
			return nil, fmt.Errorf("%s was modified, refusing to overwrite", path)
		}
		body, err := next.execute(file)
		if err != nil {
			return nil, err
		}
		result = append(result, update{path: path, before: old, after: body})
	}
	for _, profile := range []string{"server", "gateway", "server.remote", "server.mixed"} {
		path := "configs/" + profile + ".yaml"
		data, err := root.ReadFile(path)
		if err != nil {
			return nil, err
		}
		local := profile == "server" || (profile == "server.mixed" && len(p.Names) == 0)
		body, err := p.insertTarget(data, local)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		result = append(result, update{path: path, before: data, after: body})
	}
	return result, nil
}

func (p project) insertTarget(data []byte, local bool) ([]byte, error) {
	const marker = "  # zetakit:modules"
	var b strings.Builder
	found := false
	for line := range strings.Lines(string(data)) {
		if strings.HasPrefix(line, "  "+p.Name+":") {
			return nil, fmt.Errorf("already configured: %s", p.Name)
		}
		if strings.TrimRight(line, "\r\n") == marker {
			if found {
				return nil, errors.New("duplicate zetakit:modules marker")
			}
			found = true
			fmt.Fprintf(&b, "  %s:\n", p.Name)
			if local {
				b.WriteString("    mode: local\n")
			} else {
				settings, err := remoteSettings(data, p.Name, fmt.Sprintf("127.0.0.1:%d", p.Port))
				if err != nil {
					return nil, err
				}
				b.WriteString("    mode: remote\n")
				b.WriteString(settings)
			}
		}
		b.WriteString(line)
	}
	if !found {
		return nil, errors.New("missing zetakit:modules marker")
	}
	return []byte(b.String()), nil
}

// Replace each file atomically. Restore earlier files if a later write fails.
func applyUpdates(root *os.Root, updates []update) error {
	for i, item := range updates {
		if err := replace(root, item.path, item.before, item.after); err != nil {
			for j := i - 1; j >= 0; j-- {
				u := updates[j]
				err = errors.Join(err, replace(root, u.path, u.after, u.before))
			}
			return err
		}
	}
	return nil
}

func replace(root *os.Root, path string, before, after []byte) error {
	if before == nil {
		return writeNew(root.Name(), fileset{path: after}, nil)
	}
	info, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected a regular file: %s", path)
	}
	data, err := root.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, before) {
		return fmt.Errorf("%s changed during generation", path)
	}
	if after == nil {
		return root.Remove(path)
	}
	tmp := path + ".zetakit.tmp"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = f.Write(after)
	if err = errors.Join(err, f.Close()); err == nil {
		err = root.Rename(tmp, path)
	}
	if err != nil {
		return errors.Join(err, root.Remove(tmp))
	}
	return nil
}
