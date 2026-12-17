package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
)

// Only a method disappearing from a verified generated port can retire a use
// case. A directory or a lock entry alone is not evidence of RPC ownership.
func planRemovedUseCases(root *os.Root, m manifest, updates []update) ([]update, error) {
	var removed []update
	for _, u := range updates {
		base, file, ok := strings.Cut(u.path, "/ports/inbound/")
		if !ok || (file != "command.go" && file != "query.go") {
			continue
		}
		module := strings.TrimPrefix(base, "internal/modules/")
		if m.Baseline[fxPath(module)] == "" {
			continue
		}
		pkg := strings.TrimSuffix(file, ".go")
		old, err := portUseCases(pkg, u.before)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", u.path, err)
		}
		current, err := portUseCases(pkg, u.after)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", u.path, err)
		}
		for _, name := range slices.Sorted(maps.Keys(old)) {
			if _, active := current[name]; active {
				continue
			}
			path := base + "/" + name
			body, err := retiredBody(root, path, m.Baseline[path])
			if err != nil {
				return nil, err
			}
			// A retained implementation now belongs to the developer. Never
			// re-baseline it, even if this RPC is added again later.
			delete(m.Baseline, path)
			if body != nil {
				removed = append(removed, update{path, body, nil})
			}
		}
	}
	return removed, nil
}

// Compare paths so a rename that maps to the same Go filename keeps its file.
func portUseCases(pkg string, src []byte) (map[string]struct{}, error) {
	f, err := parser.ParseFile(token.NewFileSet(), pkg+".go", src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	paths := make(map[string]struct{})
	for node := range ast.Preorder(f) {
		iface, ok := node.(*ast.InterfaceType)
		if !ok {
			continue
		}
		for _, field := range iface.Methods.List {
			if len(field.Names) == 0 {
				continue // Embedded port in Commands or Queries.
			}
			paths[useCasePath(pkg, field.Names[0].Name)] = struct{}{}
		}
	}
	return paths, nil
}

func retiredBody(root *os.Root, path, hash string) ([]byte, error) {
	info, err := root.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if hash != "" && info.Mode().IsRegular() {
		body, err := root.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if digest(body) == hash {
			return body, nil
		}
	}
	fmt.Fprintf(os.Stderr, "warning: RPC removed, keeping modified or unmanaged use case %s. Migrate or remove it manually.\n", path)
	return nil, nil
}
