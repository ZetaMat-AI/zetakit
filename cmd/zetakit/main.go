// Command zetakit scaffolds Go services and business modules.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
)

const usage = `usage:
  zetakit init -module example.com/myapp [-dir .] [-local]
  zetakit add module <name> [--empty] [-dir .] [--dry-run]
  zetakit add client <target> --to <caller> [-dir .] [--dry-run]
  zetakit proto-deps [-dir .] [--dry-run]
  zetakit generate [-dir .] [--dry-run]
  zetakit version
  zetakit doctor [-dir .]
  zetakit upgrade [-dir .] [--dry-run]`

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Fatal(err)
	}
}

func cliVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "devel"
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Println(usage)
		return nil
	case "init":
		flags := flag.NewFlagSet("zetakit init", flag.ContinueOnError)
		module := flags.String("module", "", "Go module path")
		dir := flags.String("dir", ".", "project directory")
		local := flags.Bool("local", false, "use a local ./zetakit checkout in the project")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 || *module == "" {
			return errors.New(usage)
		}
		return initProject(*dir, project{Module: *module, Local: *local})
	case "version", "--version":
		fmt.Printf("zetakit %s, template %s\n", cliVersion(), templateVersion)
		return nil
	case "doctor", "upgrade", "generate", "proto-deps":
		flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
		dir := flags.String("dir", ".", "project directory")
		var dry bool
		if args[0] != "doctor" {
			flags.BoolVar(&dry, "dry-run", false, "preview changes without writing")
		}
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New(usage)
		}
		if args[0] == "doctor" {
			return doctor(*dir)
		}
		if args[0] == "proto-deps" {
			return syncProtoDeps(*dir, dry)
		}
		if args[0] == "generate" {
			return generateRPCs(*dir, "", "", dry)
		}
		return upgrade(*dir, dry)
	case "add":
		if len(args) < 3 || (args[1] != "module" && args[1] != "client") {
			return errors.New(usage)
		}
		flags := flag.NewFlagSet("zetakit add "+args[1], flag.ContinueOnError)
		dir := flags.String("dir", ".", "project directory")
		dry := flags.Bool("dry-run", false, "show changes without writing")
		var caller string
		var empty bool
		if args[1] == "client" {
			flags.StringVar(&caller, "to", "", "module consuming the client")
		} else {
			flags.BoolVar(&empty, "empty", false, "create a service without example RPCs or storage")
		}
		if err := flags.Parse(args[3:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New(usage)
		}
		if args[1] == "module" {
			return addModule(*dir, args[2], *dry, empty)
		}
		if !moduleName.MatchString(caller) || !moduleName.MatchString(args[2]) {
			return errors.New(usage)
		}
		// Unlike make generate, add client does not regenerate the wire types.
		if err := checkContract(*dir, args[2]); err != nil {
			return err
		}
		return generateRPCs(*dir, caller, args[2], *dry)
	default:
		return errors.New(usage)
	}
}

func initProject(dir string, p project) error {
	valid := regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)
	for part := range strings.SplitSeq(p.Module, "/") {
		if !valid.MatchString(part) || strings.HasSuffix(part, ".") {
			return fmt.Errorf("invalid Go module path %q", p.Module)
		}
	}
	if p.Local {
		mod, err := os.ReadFile(filepath.Join(dir, "zetakit", "go.mod"))
		if err != nil || !strings.HasPrefix(string(mod), "module github.com/ZetaMat-AI/zetakit\n") {
			return errors.New("-local requires a ZetaKit checkout in the target's zetakit directory")
		}
	}
	files, err := p.render("project")
	if err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(dir, ".gitignore")); err == nil {
		delete(files, ".gitignore")
		log.Print("Keeping existing .gitignore. Make sure it allows *_test.go in version control.")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, name := range []string{"api/proto", "gen/go", "internal/modules"} {
		files[name+"/.gitkeep"] = nil
	}
	deps, err := lockedProtos(files[bufLock])
	if err != nil {
		return err
	}
	maps.Copy(files, deps)
	m := newManifest()
	err = m.initialize(files)
	if err != nil {
		return err
	}
	if err := writeNew(dir, files, func() error {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer root.Close()
		return tidyWithRollback(dir, root)
	}); err != nil {
		return err
	}
	fmt.Printf("Created %s in %s\nLocal quick start: APP_ENV=local go run ./cmd/server or zetakit add module order.\n", p.Module, dir)
	return nil
}

func tidy(dir string) error {
	cmd := exec.Command("go", "mod", "tidy")
	cmd.Dir, cmd.Stderr = dir, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go mod tidy in %s: %w", dir, err)
	}
	return nil
}
