package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ZetaMat-AI/zetakit/api/proto"
)

const (
	optionsPath      = "api/proto/zetakit/v1/options.proto"
	registry         = "internal/bootstrap/server/modules.gen.go"
	gatewayRegistry  = "internal/bootstrap/gateway/modules.gen.go"
	firstServicePort = 9001
)

func title(name string) string {
	var b strings.Builder
	for part := range strings.SplitSeq(name, "_") {
		if part != "" {
			b.WriteString(strings.ToUpper(part[:1]))
			b.WriteString(part[1:])
		}
	}
	return b.String()
}

func reserved(name string) bool {
	switch name {
	case "server", "gateway", "zetakit", "main", "internal", "vendor", "testdata":
		return true
	default:
		return token.IsKeyword(name)
	}
}

func addModule(dir, name string, dry, empty bool) error {
	if !moduleName.MatchString(name) ||
		reserved(name) {
		return fmt.Errorf("invalid or reserved module name %q, use lower_snake_case", name)
	}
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
	for _, parent := range []string{"internal/modules", "internal/bootstrap", "internal/clients", "cmd", "api/proto", "gen/go"} {
		path := filepath.Join(parent, name)
		_, err := root.Lstat(path)
		if err == nil {
			return fmt.Errorf("module destination already exists: %s", path)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	p, err := readProject(root)
	if err != nil {
		return err
	}
	m, before, err := loadManifest(root, p)
	if err != nil {
		return err
	}
	if err := m.requireCurrent(before); err != nil {
		return err
	}
	p.Name, p.Title = name, title(name)
	p.Annotated = true
	p.WithoutExamples = empty
	used := make(map[int]bool, len(m.Modules))
	for _, mod := range m.Modules {
		used[mod.Port] = true
	}
	p.Port = firstServicePort
	for used[p.Port] {
		p.Port++
	}
	if p.Port > 65535 {
		return errors.New("no service ports available")
	}
	updates, err := p.bindings(root)
	if err != nil {
		return err
	}
	files, err := p.render("module")
	if err != nil {
		return err
	}
	if err := generateProto(dir, root, p, files); err != nil {
		return err
	}
	m.Modules[name] = moduleConfig{Port: p.Port}
	updates, err = m.changes(before, files, updates)
	if err != nil {
		return err
	}
	if err := applyPlan(dir, root, files, updates, dry, true); err != nil {
		return err
	}
	if dry {
		return nil
	}
	fmt.Printf("Registered %s in server and gateway. Local standalone: APP_ENV=local go run ./cmd/%s (127.0.0.1:%d)\n", name, name, p.Port)
	if !empty {
		fmt.Printf("Connect: /%s.v1.%sService/{Put,Get}\n", name, p.Title)
	}
	return nil
}

// Only update an intact generated registry. Handwritten bindings live in module.go.
func readProject(root *os.Root) (project, error) {
	var p project
	data, err := root.ReadFile(registry)
	if err != nil {
		return p, fmt.Errorf("expected a zetakit init project: %w", err)
	}
	p, err = readModule(root)
	if err != nil {
		return p, err
	}
	file, err := parser.ParseFile(token.NewFileSet(), registry, data, parser.ImportsOnly)
	if err != nil {
		return p, err
	}
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return p, err
		}
		if name, ok := strings.CutPrefix(path, p.Module+"/internal/bootstrap/"); ok {
			p.Names = append(p.Names, name)
		}
	}
	slices.Sort(p.Names)
	return p, nil
}

// Run Buf on the new schema in isolation so other contracts are never regenerated.
func generateProto(dir string, root *os.Root, p project, files fileset) error {
	name := p.Name
	tmp, err := os.MkdirTemp("", "zetakit-proto-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	src := "api/proto/" + name + "/v1/" + name + ".proto"
	options, err := root.ReadFile(optionsPath)
	if errors.Is(err, fs.ErrNotExist) {
		options, err = schema.Options(p.Module), nil
		files[optionsPath] = options
	}
	if err != nil {
		return err
	}
	// Use the project's pinned Buf dependencies in the isolated input tree.
	inputs := fileset{src: files[src], optionsPath: options}
	for _, path := range []string{"buf.yaml", "buf.lock"} {
		inputs[path], err = root.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s for Protovalidate (review zetakit upgrade): %w", path, err)
		}
	}
	if err := writeNew(tmp, inputs, nil); err != nil {
		return err
	}
	cmd := exec.Command("buf", "generate", tmp, "--template", "buf.gen.yaml", "--output", tmp)
	cmd.Dir, cmd.Stderr = dir, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("buf generate: %w", err)
	}
	p.Names = []string{name}
	contracts, err := readServices(tmp, p, nil)
	if err != nil {
		return err
	}
	if !contracts[name].generatesInbound() {
		return fmt.Errorf("missing annotations for %s", name)
	}
	svc := newInboundService(p, contracts[name])
	if err := svc.renderBindings(files); err != nil {
		return err
	}
	if err := renderInbound(files, "internal/bootstrap/"+name+"/module.go", "storage", svc); err != nil {
		return err
	}
	if err := renderInbound(files, "internal/modules/"+name+"/application/permission/permission_test.go", "policy_test", svc); err != nil {
		return err
	}
	output := os.DirFS(tmp)
	const optionGo = "gen/go/zetakit/v1/options.pb.go"
	generated, err := fs.ReadFile(output, optionGo)
	if err != nil {
		return err
	}
	current, err := root.ReadFile(optionGo)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		files[optionGo] = generated
	case err != nil:
		return err
	case !bytes.Equal(current, generated):
		return fmt.Errorf("%s is stale, run make generate", optionGo)
	}
	return fs.WalkDir(output, "gen/go/"+name, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files[path], err = fs.ReadFile(output, path)
		return err
	})
}
