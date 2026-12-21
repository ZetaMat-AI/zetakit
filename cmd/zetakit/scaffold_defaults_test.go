package main

import (
	"os"
	"strings"
	"testing"
)

func TestProjectDefaults(t *testing.T) {
	files, err := (project{Module: "example.com/shop"}).render("project")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(files["go.mod"]), "github.com/ZetaMat-AI/zetakit v1.7.1\n") {
		t.Fatal("unexpected ZetaKit runtime dependency")
	}
	rules := string(files[".gitignore"])
	if strings.Contains(rules, "*_test.go") || !strings.Contains(rules, "*.test\n") {
		t.Fatal("track Go tests and ignore test binaries")
	}
}

func TestTemplateTestMigration(t *testing.T) {
	const path = "internal/platform/config/load_test.go"
	for _, version := range []string{"1.2.0", "1.3.0", templateVersion} {
		t.Run(version, func(t *testing.T) {
			m := newManifest()
			m.Template = version
			m.track(fileset{path: []byte("package config")})
			if err := m.validate(project{}); err != nil {
				t.Fatal(err)
			}
			if err := m.requireCurrent(fileset{lockPath: []byte("lock")}); err != nil {
				t.Fatal(err)
			}
			if m.missingLegacyTest(path, os.ErrNotExist) != (version != templateVersion) {
				t.Fatal("only old templates may omit test sources")
			}
			if m.missingLegacyTest(path, os.ErrPermission) || m.missingLegacyTest("config.go", os.ErrNotExist) {
				t.Fatal("unexpectedly skipped an unreadable test or missing source")
			}
		})
	}
}
