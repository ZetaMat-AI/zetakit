package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// Let the Go tool parse quoted paths, comments, versioned and grouped replaces.
// go mod edit -json reads only go.mod and does not resolve dependencies.
func readModule(root *os.Root) (project, error) {
	const kit = "github.com/ZetaMat-AI/zetakit"
	type module struct{ Path, Version string }
	var mod struct {
		Module  module
		Require []module
		Replace []struct{ Old, New module }
	}
	cmd := exec.Command("go", "mod", "edit", "-json", "go.mod")
	cmd.Dir = root.Name()
	data, err := cmd.Output()
	if err != nil {
		return project{}, fmt.Errorf("read go.mod: %w", err)
	}
	if err := json.Unmarshal(data, &mod); err != nil {
		return project{}, err
	}
	if mod.Module.Path == "" {
		return project{}, errors.New("missing module path in go.mod")
	}
	p := project{Module: mod.Module.Path}
	var version string
	for _, req := range mod.Require {
		if req.Path == kit {
			version = req.Version
			break
		}
	}
	for _, r := range mod.Replace {
		if r.Old.Path != kit {
			continue
		}
		if r.Old.Version == "" {
			p.Local = r.New.Version == ""
			continue
		}
		if r.Old.Version == version {
			p.Local = r.New.Version == ""
			break
		}
	}
	return p, nil
}
