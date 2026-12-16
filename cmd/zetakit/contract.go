package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Verify the Go wire types as well as the service signature. A renamed or
// retyped field can otherwise leave the generated adapter uncompilable.
func checkContract(dir, module string) error {
	tmp, err := os.MkdirTemp("", "zetakit-contract-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	cmd := exec.Command("buf", "generate", "--path", "api/proto/"+module, "--output", tmp)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=readonly")
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("check %s contract: %w", module, err)
	}
	base := filepath.Join("gen", "go", module)
	count := 0
	err = filepath.WalkDir(filepath.Join(tmp, base), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, err := filepath.Rel(tmp, path)
		if err != nil {
			return err
		}
		want, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		got, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil || !bytes.Equal(want, got) {
			return fmt.Errorf("%s missing or stale, run make generate", rel)
		}
		count++
		return nil
	})
	if err != nil {
		return err
	}
	if count == 0 {
		return errors.New("no generated Go contract")
	}
	return nil
}
