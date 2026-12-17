package main

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmptyServiceLifecycle(t *testing.T) {
	if _, err := exec.LookPath("buf"); err != nil {
		t.Skip("requires buf")
	}
	p := project{Module: "example.com/sample", Name: "item", Title: "Item", Names: []string{"item"}, Port: 9001}
	files, err := p.render("project")
	if err != nil {
		t.Fatal(err)
	}
	module, err := p.render("module")
	if err != nil {
		t.Fatal(err)
	}
	maps.Copy(files, module)
	m := newManifest()
	m.Modules[p.Name] = moduleConfig{Port: p.Port}
	if err := m.initialize(files); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := writeNew(dir, files, nil); err != nil {
		t.Fatal(err)
	}
	const (
		protoPath = "api/proto/item/v1/item.proto"
		base      = "internal/modules/item/"
		query     = base + "application/query/lookup.go"
		mapping   = base + "adapters/inbound/permission.go"
		storage   = "internal/bootstrap/item/module.go"
		header    = `syntax = "proto3";
package item.v1;
option go_package="example.com/sample/gen/go/item/v1;itemv1";
`
		empty      = header + "service ItemService {}"
		annotation = `option (zetakit.v1.method) = {operation: QUERY permission:{has:"item:read"}};`
		active     = header + `import "zetakit/v1/options.proto";
service ItemService { rpc Lookup(LookupRequest) returns (LookupResponse) {` + annotation + `} }
message LookupRequest {}
message LookupResponse { string name = 1; }`
	)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		t.Helper()
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	generate := func(src string) {
		t.Helper()
		write(protoPath, src)
		if err := generateRPCs(dir, "", "", false); err != nil {
			t.Fatal(err)
		}
	}
	generate(empty)
	for _, side := range []string{"command", "query"} {
		if strings.Contains(read(base+"application/"+side+"/service.go"), "permission.Policies") {
			t.Fatalf("legacy %s constructor still requires an unbound policy provider", side)
		}
	}
	custom := read(storage) + "\n// team storage\n"
	write(storage, custom)
	generate(active)
	if !strings.Contains(read(mapping), "ItemServiceLookupProcedure") || !strings.Contains(read(query), "LookupInput") {
		t.Fatal("first annotated method was not assembled")
	}
	lock, fx := read(lockPath), read(fxPath(p.Name))
	for _, invalid := range []string{header, header + "service OtherService {}", strings.Replace(active, annotation, "", 1)} {
		write(protoPath, invalid)
		if err := generateRPCs(dir, "", "", false); err == nil || lock != read(lockPath) || fx != read(fxPath(p.Name)) {
			t.Fatal("missing service or unannotated RPC treated as an empty service")
		}
	}
	write(protoPath, empty)
	if err := generateRPCs(dir, "", "", true); err != nil || lock != read(lockPath) || read(query) == "" {
		t.Fatalf("dry run changed files: %v", err)
	}
	generate(empty)
	if _, err := os.Stat(filepath.Join(dir, query)); !os.IsNotExist(err) {
		t.Fatalf("starter was not removed: %v", err)
	}
	for _, path := range []string{fxPath(p.Name), mapping, base + "AGENTS.md", base + "application/permission/permission.go", base + "adapters/inbound/connect/handler.go", base + "ports/inbound/query.go", lockPath} {
		body := read(path)
		if strings.Contains(body, "Lookup") || strings.Contains(body, "item:read") || strings.Contains(body, query) {
			t.Fatalf("stale RPC in %s", path)
		}
	}
	if !strings.Contains(read(fxPath(p.Name)), "fx.Module(") || strings.Contains(read(fxPath(p.Name)), "query.New") {
		t.Fatal("empty service needs Fx assembly without query bindings")
	}
	lock = read(lockPath)
	generate(empty)
	if lock != read(lockPath) || read(storage) != custom {
		t.Fatal("empty generation was not stable")
	}
	generate(active)
	if !strings.Contains(read(query), "LookupInput") || read(storage) != custom {
		t.Fatal("method not restored or storage overwritten")
	}
}

func TestEmptyModuleTemplate(t *testing.T) {
	p := project{Module: "example.com/sample", Name: "item", Title: "Item", Annotated: true, WithoutExamples: true}
	files, err := p.render("module")
	if err != nil {
		t.Fatal(err)
	}
	body := string(files["api/proto/item/v1/item.proto"])
	if !strings.Contains(body, "service ItemService {}") || strings.Contains(body, "import ") || strings.Contains(body, "rpc ") {
		t.Fatalf("unexpected contract: %s", body)
	}
	const base = "internal/modules/item/"
	for _, path := range []string{"application/command/put.go", "application/query/get.go", "domain/record.go", "ports/outbound/store.go", "adapters/outbound/memory/store.go"} {
		if files[base+path] != nil {
			t.Errorf("unexpected example %s", path)
		}
	}
	for _, side := range []string{"command", "query"} {
		if !strings.Contains(string(files[base+"application/"+side+"/service.go"]), "func New() *Service") {
			t.Errorf("%s constructor requires example storage", side)
		}
	}
	storage, err := renderFile("templates/inbound/storage.go.tmpl", newInboundService(p, contract{Empty: true}))
	if err != nil || !strings.Contains(string(storage), "var storage = fx.Options()") || strings.Contains(string(storage), "memory") {
		t.Fatalf("unexpected storage: %s, %v", storage, err)
	}
}
