package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
)

func lockProject(root *os.Root, dry bool) (func(), error) {
	if dry {
		return func() {}, nil
	}
	const lock = "internal/bootstrap/.zetakit.lock"
	file, err := root.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	release := func() { _ = root.Remove(lock) }
	if err := file.Close(); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

func applyPlan(dir string, root *os.Root, files fileset, updates []update, dry, runTidy bool) error {
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if _, err := root.Lstat(path); err == nil {
			return fmt.Errorf("file already exists: %s", path)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if dry {
			fmt.Println("create", path)
		}
	}
	if dry {
		for _, u := range updates {
			if u.after == nil {
				fmt.Println("remove", u.path)
				continue
			}
			fmt.Println("update", u.path)
		}
		return nil
	}
	return writeNew(dir, files, func() error {
		if err := applyUpdates(root, updates); err != nil {
			return err
		}
		if !runTidy {
			return nil
		}
		if err := tidyWithRollback(dir, root); err != nil {
			for _, u := range slices.Backward(updates) {
				err = errors.Join(err, replace(root, u.path, u.after, u.before))
			}
			return err
		}
		return nil
	})
}

func tidyWithRollback(dir string, root *os.Root) error {
	originals := fileset{}
	for _, name := range []string{"go.mod", "go.sum"} {
		b, err := root.ReadFile(name)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		originals[name] = b
	}
	err := tidy(dir)
	if err == nil {
		return nil
	}
	for name, before := range originals {
		now, readErr := root.ReadFile(name)
		if errors.Is(readErr, fs.ErrNotExist) && before == nil {
			continue
		}
		if readErr != nil {
			err = errors.Join(err, readErr)
			continue
		}
		if before == nil {
			err = errors.Join(err, root.Remove(name))
			continue
		}
		if !bytes.Equal(before, now) {
			err = errors.Join(err, replace(root, name, now, before))
		}
	}
	return err
}
