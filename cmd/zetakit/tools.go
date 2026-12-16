package main

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/pmezard/go-difflib/difflib"
	"go.yaml.in/yaml/v3"
)

func inspect(dir string) (project, manifest, []byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return project{}, manifest{}, nil, err
	}
	defer root.Close()
	p, err := readProject(root)
	if err != nil {
		return p, manifest{}, nil, err
	}
	m, b, err := loadManifest(root, p)
	p.Local = m.Local
	return p, m, b, err
}

// Local tests are generated on developer machines but absent in a fresh clone.
func missingLocalTest(path string, err error) bool {
	return strings.HasSuffix(path, "_test.go") && errors.Is(err, os.ErrNotExist)
}

func doctor(dir string) error {
	p, m, _, err := inspect(dir)
	if err != nil {
		return fmt.Errorf("%w\nFor a legacy project, initialize a separate project, recreate modules in port order, review diffs and migrate configuration before adopting zetakit.yaml", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var issues []error
	if err := m.requireCurrent(); err != nil {
		issues = append(issues, err)
	}
	for _, tool := range []string{"go", "buf", "make", "dagger"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			if tool == "dagger" {
				fmt.Println("optional: Dagger unavailable")
				continue
			}
			issues = append(issues, err)
			continue
		}
		fmt.Println(tool, path)
	}
	contracts := slices.Clone(p.Names)
	if slices.ContainsFunc(p.Names, func(name string) bool { return m.Baseline[fxPath(name)] != "" }) {
		contracts = append(contracts, "zetakit")
	}
	for _, name := range contracts {
		if err := checkContract(dir, name); err != nil {
			issues = append(issues, err)
		}
	}
	generated, err := projectFiles(dir, p, m)
	if err != nil {
		issues = append(issues, err)
	}
	for path, expected := range generated {
		got, err := root.ReadFile(path)
		if missingLocalTest(path, err) {
			continue
		}
		if err != nil || !bytes.Equal(expected, got) {
			issues = append(issues, fmt.Errorf("%s differs from Proto or client declarations, run make generate", path))
		}
	}
	for _, path := range []string{registry, gatewayRegistry} {
		expected, err := p.execute("templates/project/" + path + ".tmpl")
		if err != nil {
			return err
		}
		got, err := root.ReadFile(path)
		if err != nil || !bytes.Equal(expected, got) {
			issues = append(issues, fmt.Errorf("inconsistent registry: %s", path))
		}
	}
	for path, hash := range m.Baseline {
		b, err := root.ReadFile(path)
		if missingLocalTest(path, err) {
			continue
		}
		if err != nil {
			issues = append(issues, err)
			continue
		}
		if strings.HasSuffix(path, ".gen.go") && digest(b) != hash {
			issues = append(issues, fmt.Errorf("%s: generated file changed", path))
		}
	}
	for _, args := range [][]string{{"go", "version"}, {"buf", "--version"}, {"go", "run", "./dagger/architecture"}, {"go", "run", "./dagger/fx"}} {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = dir
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			issues = append(issues, fmt.Errorf("%s: %w", strings.Join(args, " "), err))
		}
	}
	return errors.Join(issues...)
}

// upgrade produces review artifacts only. Never diff user edits into a patch.
func upgrade(dir string, dry bool) error {
	p, m, before, err := inspect(dir)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	files, err := p.render("project")
	if err != nil {
		return err
	}
	for _, name := range p.Names {
		p.Name, p.Title, p.Port = name, title(name), m.Modules[name]
		module := p
		module.Annotated = m.Baseline[fxPath(name)] != ""
		generated, err := module.render("module")
		if err != nil {
			return err
		}
		maps.Copy(files, generated)
	}
	generatedRPCs, err := projectFiles(dir, p, m)
	if err != nil {
		return err
	}
	for _, name := range p.Names {
		if generatedRPCs[fxPath(name)] == nil {
			continue
		}
		// Do not restore starter code over project-owned use cases.
		for _, path := range starterPaths(name) {
			delete(files, path)
		}
	}
	maps.Copy(files, generatedRPCs)
	var patch, notes strings.Builder
	fmt.Fprintf(&notes, "# ZetaKit %s → %s\n\nReview with git apply --check zetakit-upgrade.patch before applying it manually. Run make check afterwards. Review configuration and contract changes separately.\n", m.Template, templateVersion)
	if _, ok := m.Baseline["internal/platform/discovery/directory.go"]; !ok {
		notes.WriteString("\nService discovery is opt-in. Review go.mod separately and add the matching ZetaKit core and github.com/ZetaMat-AI/zetakit/contrib/nacos modules. Local builds need replace directives for both. Run go mod tidy. Keep existing endpoint settings until registry.enabled is configured.\n")
	}
	if m.Schema == 1 {
		notes.WriteString("\nClient dependencies now cover the complete service. Move custom mappings into separate handwritten files. Review and retire old *_rpc.go files listed below before building. Rename Get and Put consumers to <Service>Getter and <Service>Writer. Run make generate after applying the patch.\n")
	}
	for _, name := range p.Names {
		if err := planInboundSplit(root, name, m.Baseline, files, &patch, &notes); err != nil {
			return err
		}
	}
	for _, path := range slices.Sorted(maps.Keys(m.Baseline)) {
		if _, ok := files[path]; !ok {
			fmt.Fprintln(&notes, "- Review separately (project-owned or retired):", path)
			if m.Schema == 1 && strings.HasSuffix(path, "_rpc.go") {
				delete(m.Baseline, path)
			}
		}
	}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if path == "go.mod" || strings.HasPrefix(path, "configs/") || (strings.HasPrefix(path, "api/") && path != optionsPath) {
			continue
		}
		old, err := root.ReadFile(path)
		hash, known := m.Baseline[path]
		from := "a/" + path
		switch {
		case errors.Is(err, os.ErrNotExist) && !known:
			from = "/dev/null"
		case err != nil || !known || digest(old) != hash:
			fmt.Fprintln(&notes, "- Review manually:", path)
			continue
		case bytes.Equal(old, files[path]):
			continue
		}
		if err := appendDiff(&patch, from, "b/"+path, old, files[path]); err != nil {
			return err
		}
		m.Baseline[path] = digest(files[path])
	}
	m.Schema, m.Template = schemaVersion, templateVersion
	after, err := yaml.Marshal(m)
	if err != nil {
		return err
	}
	if !bytes.Equal(before, after) {
		if err := appendDiff(&patch, "a/"+manifestPath, "b/"+manifestPath, before, after); err != nil {
			return err
		}
	}
	if patch.Len() == 0 {
		notes.WriteString("\nNo automatic changes.\n")
	}
	if dry {
		fmt.Print(notes.String(), patch.String())
		return nil
	}
	if err := writeNew(dir, fileset{"zetakit-upgrade.patch": []byte(patch.String()), "zetakit-migration.md": []byte(notes.String())}, nil); err != nil {
		return err
	}
	fmt.Println("Review zetakit-upgrade.patch and zetakit-migration.md. No changes applied.")
	return nil
}

// Plan the two new files and the retired file together to avoid duplicate
// declarations. A customized port must be split by its owner.
func planInboundSplit(root *os.Root, name string, baseline map[string]string, files fileset, patch, notes *strings.Builder) error {
	dir := "internal/modules/" + name + "/ports/inbound/"
	old := dir + "service.go"
	hash, legacy := baseline[old]
	if !legacy {
		return nil
	}
	command, query := dir+"command.go", dir+"query.go"
	body, err := root.ReadFile(old)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_, commandErr := root.Lstat(command)
	_, queryErr := root.Lstat(query)
	if digest(body) != hash || !errors.Is(commandErr, os.ErrNotExist) || !errors.Is(queryErr, os.ErrNotExist) {
		delete(files, command)
		delete(files, query)
		fmt.Fprintf(notes, "- Manually split %s into command.go and query.go, preserving custom operations. Embed small interfaces in Commands and Queries.\n", old)
		return nil
	}
	delete(baseline, old)
	return appendDiff(patch, "a/"+old, "/dev/null", body, nil)
}

func appendDiff(out *strings.Builder, from, to string, a, b []byte) error {
	if len(a) > 0 && a[len(a)-1] != '\n' || len(b) > 0 && b[len(b)-1] != '\n' {
		return fmt.Errorf("manual migration required for %s (missing trailing newline)", from)
	}
	lines := func(b []byte) []string {
		if len(b) == 0 {
			return nil
		}
		return strings.SplitAfter(string(b), "\n")[:bytes.Count(b, []byte("\n"))]
	}
	return difflib.WriteUnifiedDiff(out, difflib.UnifiedDiff{FromFile: from, ToFile: to, A: lines(a), B: lines(b), Context: 3})
}
