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
)

func inspect(dir string) (project, manifest, fileset, error) {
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
	return p, m, b, err
}

// Only legacy templates instructed projects to ignore test sources.
func (m manifest) missingLegacyTest(path string, err error) bool {
	return m.ignoredTestSources() && strings.HasSuffix(path, "_test.go") && errors.Is(err, os.ErrNotExist)
}

// Older projects may keep their architecture checks or remove them independently.
const legacyArchitectureDir = "dagger/architecture/"

func doctor(dir string) error {
	p, m, before, err := inspect(dir)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	fmt.Printf("zetakit %s, template %s, project template %s\n", cliVersion(), templateVersion, m.Template)
	if m.ignoredTestSources() {
		fmt.Println("Legacy template: review auth configuration and ignored *_test.go files with zetakit upgrade --dry-run.")
	}
	var issues []error
	if err := m.requireCurrent(before); err != nil {
		issues = append(issues, err)
	} else if before[lockPath] == nil {
		issues = append(issues, errors.New("legacy zetakit.yaml: run zetakit generate to split out zetakit.lock"))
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
		if m.missingLegacyTest(path, err) {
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
		if strings.HasPrefix(path, legacyArchitectureDir) {
			continue
		}
		b, err := root.ReadFile(path)
		if strings.HasPrefix(path, protoDir) && (err != nil || digest(b) != hash) {
			issues = append(issues, fmt.Errorf("%s: check local edits and run make proto-deps", path))
			continue
		}
		if m.missingLegacyTest(path, err) {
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
	for _, args := range [][]string{{"go", "version"}, {"go", "list", "-mod=readonly", "-m", "github.com/ZetaMat-AI/zetakit"}, {"buf", "--version"}, {"go", "run", "./dagger/fx"}} {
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
		p.Name, p.Title, p.Port = name, title(name), m.Modules[name].Port
		module := p
		module.Annotated = m.Baseline[fxPath(name)] != ""
		// Keep the original scaffold choice even after the first RPC is added.
		base := "internal/modules/" + name + "/"
		module.WithoutExamples = module.Annotated && m.Baseline[base+"domain/record.go"] == "" && m.Baseline[base+"adapters/outbound/memory/store.go"] == ""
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
	fmt.Fprintf(&notes, "# ZetaKit %s → %s\n\nReview with git apply --check zetakit-upgrade.patch before applying it manually. Run make proto-deps and make check afterwards. Review configuration and contract changes separately.\n", m.Template, templateVersion)
	if m.Schema == 1 || m.ignoredTestSources() {
		notes.WriteString(`
- Check every entry point before deployment. Set auth.enabled=true and provide auth.Authenticator. Disabled auth requires APP_ENV=local, including Fx checks. Never set this in deployment defaults.
- Review .gitignore, restore missing tests and track *_test.go. Run make generate for generated permission tests. Recover handwritten tests separately.
- Review go.mod and go.sum manually. New projects use github.com/ZetaMat-AI/zetakit v1.7.1. Check replacements with go list -m github.com/ZetaMat-AI/zetakit before changing the dependency.
`)
	}
	if _, ok := m.Baseline["buf.lock"]; !ok {
		notes.WriteString("\nProtovalidate: use a ZetaKit revision with connectvalidate. Merge the buf.build/bufbuild/protovalidate dependency into buf.yaml, preserve other dependencies and review buf.lock. Run buf dep update if merging an existing lock. Review go.mod for the matching gRPC version and local CLI tool, then run go mod tidy. Add constraints to existing requests explicitly and run make generate.\n")
	}
	if _, ok := m.Baseline["internal/platform/discovery/directory.go"]; !ok {
		notes.WriteString("\nService discovery is opt-in. Review go.mod separately and add the matching ZetaKit core and github.com/ZetaMat-AI/zetakit/contrib/nacos modules. Local builds need replace directives for both. Run go mod tidy. Keep existing endpoint settings until registry.enabled is configured.\n")
	}
	if m.Schema == 1 {
		notes.WriteString("\nClient dependencies now cover the complete service. Move custom mappings into separate handwritten files. Review and retire old *_rpc.go files listed below before building. Rename Get and Put consumers to <Service>Getter and <Service>Writer. Run make generate after applying the patch.\n")
	}
	if err := retireMiddleware(root, m.Baseline, &patch, &notes); err != nil {
		return err
	}
	for _, name := range p.Names {
		if err := retireAuthorization(root, name, m.Baseline, &patch, &notes); err != nil {
			return err
		}
		if err := planInboundSplit(root, name, m.Baseline, files, &patch, &notes); err != nil {
			return err
		}
	}
	// Release the old template files without deleting project-owned rules.
	if releaseArchitecture(m.Baseline) {
		notes.WriteString("\nArchitecture checks are now project-owned. Existing sources stay in place. Review Makefile, justfile and dagger/ci hooks if you want to keep running them automatically.\n")
	}
	for _, path := range slices.Sorted(maps.Keys(m.Baseline)) {
		if strings.HasPrefix(path, protoDir) {
			continue
		}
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
		case known && m.missingLegacyTest(path, err):
			// Restore only test sources for which the template has a replacement.
			fmt.Fprintln(&notes, "- Restore template test (review any local assertions separately):", path)
			from = "/dev/null"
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
	after, err := m.encode(before)
	if err != nil {
		return err
	}
	for _, path := range []string{manifestPath, lockPath} {
		if bytes.Equal(before[path], after[path]) {
			continue
		}
		from := "a/" + path
		if before[path] == nil {
			from = "/dev/null"
			fmt.Fprintln(&notes, "- Commit zetakit.yaml and zetakit.lock together. The CLI maintains the lock file.")
		}
		if err := appendDiff(&patch, from, "b/"+path, before[path], after[path]); err != nil {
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

func releaseArchitecture(baseline map[string]string) bool {
	before := len(baseline)
	maps.DeleteFunc(baseline, func(path, _ string) bool {
		return strings.HasPrefix(path, legacyArchitectureDir)
	})
	return len(baseline) != before
}

func retireMiddleware(root *os.Root, baseline map[string]string, patch, notes *strings.Builder) error {
	paths := []string{
		"internal/bootstrap/diagnostics.go",
		"internal/platform/auth/guard.go",
		"internal/platform/auth/guard_test.go",
	}
	if _, ok := baseline["internal/platform/auth/guard.go"]; ok {
		notes.WriteString("\nUse a ZetaKit version providing auth and connectserver.Diagnostics. Update project imports to github.com/ZetaMat-AI/zetakit/auth, including custom Fx providers and tests. Review both bootstrap modules and migrate any custom guard behavior before applying the patch.\n")
	}
	for _, path := range paths {
		if err := planRetirement(root, path, baseline, patch, notes, false); err != nil {
			return err
		}
	}
	return nil
}

func retireAuthorization(root *os.Root, name string, baseline map[string]string, patch, notes *strings.Builder) error {
	for _, group := range []string{"command", "query"} {
		path := "internal/modules/" + name + "/application/" + group + "/authorization.gen.go"
		if err := planRetirement(root, path, baseline, patch, notes, true); err != nil {
			return err
		}
	}
	return nil
}

// Only propose deleting unmodified, tracked files. Never change the working tree.
func planRetirement(root *os.Root, path string, baseline map[string]string, patch, notes *strings.Builder, generated bool) error {
	hash, ok := baseline[path]
	if !ok {
		return nil
	}
	body, err := root.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		delete(baseline, path)
		return nil
	}
	if err != nil {
		return err
	}
	if digest(body) != hash || (generated && !bytes.HasPrefix(body, []byte("// Code generated by zetakit."))) {
		fmt.Fprintln(notes, "- Preserve custom code and review manually:", path)
		return nil
	}
	if err := appendDiff(patch, "a/"+path, "/dev/null", body, nil); err != nil {
		return err
	}
	delete(baseline, path)
	if generated {
		fmt.Fprintln(notes, "- RPC authorization moves to the Connect server interceptor. Check direct callers before retiring", path)
	}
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
