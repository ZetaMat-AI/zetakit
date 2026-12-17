package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
)

type service struct {
	Module, Caller, Target, Title string
	Methods                       []method
}

func (p project) clientRegistry(deps []service) ([]byte, error) {
	var adapters []service
	for _, dep := range deps {
		if len(dep.Methods) > 0 {
			adapters = append(adapters, dep)
		}
	}
	return renderFile("templates/client/clients.go.tmpl", struct {
		project
		Dependencies, Adapters []service
	}{p, deps, adapters})
}

// Render services and their callers from one descriptor set. The manifest stores edges,
// never a copy of the methods or their signatures.
func projectFiles(dir string, p project, m manifest) (fileset, error) {
	targets := map[string]bool{}
	for _, mod := range m.Modules {
		for _, target := range mod.Clients {
			targets[target] = true
		}
	}
	services, err := readServices(dir, p, targets)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files := fileset{}
	for _, caller := range p.Names {
		p.Name, p.Title = caller, title(caller)
		if err := planInbound(root, p, m, services[caller], files); err != nil {
			return nil, fmt.Errorf("%s: %w", caller, err)
		}
		var deps []service
		names := slices.Clone(m.Modules[caller].Clients)
		slices.Sort(names)
		for _, target := range names {
			dep := service{Module: p.Module, Caller: caller, Target: target, Title: title(target), Methods: services[target].Methods}
			deps = append(deps, dep)
			for sub, tmpl := range map[string]string{"ports/outbound": "port", "adapters/outbound/connect": "adapter"} {
				path := "internal/modules/" + caller + "/" + sub + "/" + target + ".gen.go"
				if len(dep.Methods) == 0 && m.Baseline[path] == "" {
					continue
				}
				body, err := renderFile("templates/client/"+tmpl+".go.tmpl", dep)
				if err != nil {
					return nil, err
				}
				files[path] = body
			}
		}
		body, err := p.clientRegistry(deps)
		if err != nil {
			return nil, err
		}
		files["internal/bootstrap/"+caller+"/clients.gen.go"] = body
	}
	return files, nil
}

// A new edge and all affected generated files share one preflight and rollback.
func generateRPCs(dir, caller, target string, dry bool) error {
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
	p, m, before, err := inspect(dir)
	if err != nil {
		return err
	}
	if err := m.requireCurrent(before); err != nil {
		return err
	}
	var updates []update
	mod, known := m.Modules[caller]
	if caller != "" && !known {
		return fmt.Errorf("unknown caller %q", caller)
	}
	if caller != "" && !slices.Contains(mod.Clients, target) {
		mod.Clients = append(mod.Clients, target)
		slices.Sort(mod.Clients)
		m.Modules[caller] = mod
		if err := m.validateGraph(); err != nil {
			return err
		}
		cfg, err := clientConfig(root, caller, target)
		if err != nil {
			return err
		}
		updates = append(updates, cfg)
	}
	expected, err := projectFiles(dir, p, m)
	if err != nil {
		return err
	}
	files := fileset{}
	for _, path := range slices.Sorted(maps.Keys(expected)) {
		body := expected[path]
		old, err := root.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			files[path] = body
			continue
		}
		if err != nil {
			return err
		}
		if m.Baseline[path] != digest(old) {
			return fmt.Errorf("%s is untracked or modified, refusing to overwrite", path)
		}
		if bytes.Equal(body, old) {
			continue
		}
		updates = append(updates, update{path, old, body})
	}
	removed, err := planRemovedUseCases(root, m, updates)
	if err != nil {
		return err
	}
	if caller != "" && len(removed) > 0 {
		return fmt.Errorf("RPCs were removed: run make generate before adding a client")
	}
	updates = append(updates, removed...)
	if len(files) == 0 && len(updates) == 0 && before[lockPath] != nil {
		return nil
	}
	updates, err = m.changes(before, files, updates)
	if err != nil {
		return err
	}
	if err := applyPlan(dir, root, files, updates, dry, false); err != nil {
		return err
	}
	if !dry {
		for _, u := range removed {
			fmt.Println("removed", u.path)
		}
		fmt.Printf("Synchronized files: %d created, %d updated, %d removed\n",
			len(files), len(updates)-len(removed), len(removed))
	}
	return nil
}
