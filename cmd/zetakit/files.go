package main

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/template"

	"github.com/ZetaMat-AI/zetakit/api/proto"
)

//go:embed templates templates/project/.agent templates/project/.gitignore.tmpl templates/project/.golangci.yml.tmpl templates/module/.agent
var templates embed.FS

type project struct {
	Module          string
	Local           bool
	Annotated       bool
	WithoutExamples bool
	Name            string
	Title           string
	Names           []string
	Port            int
}

type fileset map[string][]byte

func (p project) render(kind string) (fileset, error) {
	files := make(fileset)
	base := "templates/" + kind
	err := fs.WalkDir(templates, base, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name := strings.TrimSuffix(strings.TrimPrefix(path, base+"/"), ".tmpl")
		name = strings.ReplaceAll(name, "NAME", p.Name)
		if strings.HasSuffix(name, ".raw") {
			files[strings.TrimSuffix(name, ".raw")], err = templates.ReadFile(path)
			return err
		}
		files[name], err = p.execute(path)
		return err
	})
	if err == nil && kind == "project" {
		files[optionsPath] = schema.Options(p.Module)
	}
	if err == nil && kind == "module" {
		if p.WithoutExamples {
			base := "internal/modules/" + p.Name + "/"
			for _, path := range []string{
				"domain/record.go", "ports/outbound/store.go", "adapters/outbound/memory/store.go",
				"application/command/put.go", "application/query/get.go",
			} {
				delete(files, base+path)
			}
		}
		files["internal/bootstrap/"+p.Name+"/clients.gen.go"], err = p.clientRegistry(nil)
	}
	return files, err
}

func (p project) execute(path string) ([]byte, error) {
	return renderFile(path, p)
}

func renderFile(path string, p any) ([]byte, error) {
	t, err := template.New(filepath.Base(path)).Funcs(template.FuncMap{"title": title}).ParseFS(templates, path)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, p); err != nil {
		return nil, err
	}
	if strings.HasSuffix(path, ".go.tmpl") {
		return format.Source(buf.Bytes())
	}
	return buf.Bytes(), nil
}

// Preflight every destination and use exclusive creation even after the check.
func writeNew(dir string, files fileset, finish func() error) (err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		_, err := root.Lstat(name)
		if err == nil {
			return fmt.Errorf("file already exists: %s", filepath.Join(dir, name))
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	var created, dirs []string
	defer func() {
		if err == nil {
			return
		}
		for _, name := range created {
			err = errors.Join(err, root.Remove(name))
		}
		for _, dir := range slices.Backward(dirs) {
			_ = root.Remove(dir)
		}
	}()
	for _, name := range names {
		var missing []string
		for dir := filepath.Dir(name); dir != "."; dir = filepath.Dir(dir) {
			if _, err := root.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
				break
			}
			missing = append(missing, dir)
		}
		slices.Reverse(missing)
		dirs = append(dirs, missing...)
		if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}
		file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		created = append(created, name)
		_, err = file.Write(files[name])
		if err := errors.Join(err, file.Close()); err != nil {
			return err
		}
	}
	if finish != nil {
		return finish()
	}
	return nil
}
