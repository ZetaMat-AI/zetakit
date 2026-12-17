package main

import (
	"bytes"
	"errors"
	"os"
	"testing"
)

func TestRetireUseCases(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const base = "internal/modules/order/"
	const dir = base + "application/query/"
	const port = base + "ports/inbound/query.go"
	const before = `package inbound
type Getter interface { Get() }
type DetailPort interface { Detail() }
type LookupPort interface { Lookup() }
type MissingPort interface { Missing() }
type ManualPort interface { Manual() }
type LinkPort interface { Link() }
type Queries interface { Getter; DetailPort; LookupPort; MissingPort; ManualPort; LinkPort }
`
	const after = `package inbound
type LookupPort interface { Lookup(string) }
type Queries interface { LookupPort }
`
	m := newManifest()
	original := fileset{
		port:               []byte(before),
		fxPath("order"):    []byte("module"),
		dir + "get.go":     []byte("starter"),
		dir + "detail.go":  []byte("manual changes"),
		dir + "lookup.go":  []byte("active"),
		dir + "service.go": []byte("constructor"),
		dir + "helper.go":  []byte("helper"),
	}
	m.track(original)
	m.Baseline[dir+"detail.go"] = digest([]byte("original"))
	m.Baseline[dir+"link.go"] = digest(original[dir+"helper.go"])
	m.Baseline[dir+"missing.go"] = digest([]byte("already gone"))
	original[dir+"manual.go"] = []byte("untracked")
	if err := writeNew(root.Name(), original, nil); err != nil {
		t.Fatal(err)
	}
	if err := root.Symlink("helper.go", dir+"link.go"); err != nil {
		t.Fatal(err)
	}
	ports := []update{{port, []byte(before), []byte(after)}}
	removed, err := planRemovedUseCases(root, m, ports)
	if err != nil || len(removed) != 1 || removed[0].path != dir+"get.go" || removed[0].after != nil {
		t.Fatalf("unexpected removals: %v, %v", removed, err)
	}
	for _, name := range []string{"get", "detail", "link", "missing", "manual"} {
		if _, exists := m.Baseline[dir+name+".go"]; exists {
			t.Fatalf("retired %s still tracked", name)
		}
	}
	for _, name := range []string{"service", "lookup", "helper"} {
		if m.Baseline[dir+name+".go"] == "" {
			t.Fatalf("lost %s", name)
		}
	}
	plan := append(ports, removed...)
	if err := applyPlan(root.Name(), root, nil, plan, true, false); err != nil {
		t.Fatal(err)
	}
	conflict := update{dir + "helper.go", []byte("unexpected"), nil}
	if err := applyUpdates(root, append(plan, conflict)); err == nil {
		t.Fatal("expected conflict")
	}
	for path, want := range original {
		if got, err := root.ReadFile(path); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("rollback changed %s: %v", path, err)
		}
	}
	if err := applyUpdates(root, plan); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat(dir + "get.go"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("obsolete file remains")
	}
}
