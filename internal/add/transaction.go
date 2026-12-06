package add

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rdt/internal/preset"
)

const lockName = ".rdt-add.lock"

func checkArtifacts(root *os.Root, compose string, files []preset.File) error {
	planned := map[string]bool{lockName: true}
	if compose == lockName || !filepath.IsLocal(compose) {
		return errors.New("invalid Compose filename")
	}
	planned[compose] = true
	for _, file := range files {
		name, err := filepath.Localize(file.Path)
		if err != nil {
			return fmt.Errorf("invalid artifact path %q", file.Path)
		}
		if planned[name] {
			return fmt.Errorf("conflicting output path %q", file.Path)
		}
		planned[name] = true
	}

	for _, file := range files {
		name := filepath.FromSlash(file.Path)
		for dir := filepath.Dir(name); dir != "."; dir = filepath.Dir(dir) {
			if planned[dir] {
				return fmt.Errorf("artifact %q has an output file as its parent", file.Path)
			}
			info, err := root.Lstat(dir)
			if err == nil && !info.IsDir() {
				return fmt.Errorf("artifact %q has a parent that is not a directory: %s", file.Path, dir)
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("inspect parent of artifact %q: %w", file.Path, err)
			}
		}
		_, err := root.Lstat(name)
		if err == nil {
			return fmt.Errorf("artifact %q already exists", file.Path)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect artifact %q: %w", file.Path, err)
		}
	}
	return nil
}

func apply(root *os.Root, compose string, original []byte, expected os.FileInfo, merged []byte, files []preset.File, secret bool) (err error) {
	if err := root.Mkdir(lockName, 0o700); err != nil {
		return fmt.Errorf("lock Compose project: %w", err)
	}
	var created []string
	defer func() {
		if err != nil {
			for _, name := range slices.Backward(created) {
				if cleanupErr := root.Remove(name); cleanupErr != nil {
					err = errors.Join(err, fmt.Errorf("roll back %s: %w", name, cleanupErr))
				}
			}
		}
		if unlockErr := root.Remove(lockName); unlockErr != nil {
			if err == nil {
				err = fmt.Errorf("changes applied, but could not remove project lock: %w", unlockErr)
			} else {
				err = errors.Join(err, fmt.Errorf("remove project lock: %w", unlockErr))
			}
		}
	}()
	if err := checkArtifacts(root, compose, files); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if secret {
		mode = 0o600
	}
	for _, artifact := range files {
		name := filepath.FromSlash(artifact.Path)
		if err := createParents(root, filepath.Dir(name), &created); err != nil {
			return err
		}
		if err := writeNew(root, name, artifact.Data, mode, &created); err != nil {
			return fmt.Errorf("write artifact %q: %w", artifact.Path, err)
		}
	}
	if expected == nil {
		if err := writeNew(root, compose, merged, mode, &created); err != nil {
			return fmt.Errorf("create Compose: %w", err)
		}
		return nil
	}

	staged := lockName + string(filepath.Separator) + rand.Text()
	mode = expected.Mode().Perm()
	if secret {
		mode &= 0o600
	}
	if err := writeNew(root, staged, merged, mode, &created); err != nil {
		return fmt.Errorf("stage Compose: %w", err)
	}
	current, info, err := readCompose(root, compose)
	if err != nil {
		return err
	}
	if info == nil || !os.SameFile(info, expected) || info.Mode() != expected.Mode() || !bytes.Equal(current, original) {
		return errors.New("the Compose file changed while preparing the update")
	}
	if err := root.Rename(staged, compose); err != nil {
		return fmt.Errorf("publish Compose: %w", err)
	}
	return nil
}

func createParents(root *os.Root, dir string, created *[]string) error {
	if dir == "." {
		return nil
	}
	var name string
	for part := range strings.SplitSeq(dir, string(filepath.Separator)) {
		name = filepath.Join(name, part)
		info, err := root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			if err := root.Mkdir(name, 0o755); err != nil {
				return fmt.Errorf("create artifact directory %q: %w", name, err)
			}
			*created = append(*created, name)
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("artifact parent %q is not a directory", name)
		}
	}
	return nil
}

func writeNew(root *os.Root, name string, data []byte, mode os.FileMode, created *[]string) error {
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	*created = append(*created, name)
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}
