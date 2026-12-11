package preset

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const starterManifest = `format_version: 1
id: %q
compose: compose.yaml.tmpl
parameters:
  image:
    type: string
    default: nginx:stable-alpine
`

const starterCompose = `services:
  %q:
    image: {{ .Params.image | quote }}
`

// Init creates a starter preset in an existing local catalog and returns its file names.
func Init(id, dir string) ([]string, error) {
	if !presetID.MatchString(id) || !filepath.IsLocal(id) {
		return nil, errors.New("preset ID must start with a lowercase ASCII letter and contain only lowercase ASCII letters, digits, or hyphens")
	}
	if dir == "" {
		return nil, errors.New("a local preset catalog is required")
	}
	dir = filepath.Clean(dir)
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, fmt.Errorf("cannot inspect preset catalog: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("preset catalog %q must be an existing directory", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("cannot open preset catalog: %w", err)
	}
	defer root.Close()
	if opened, err := root.Stat("."); err != nil || !os.SameFile(info, opened) {
		return nil, fmt.Errorf("preset catalog %q changed while opening it", dir)
	}

	// Write the manifest last so discovery skips the preset while its template is being written.
	compose := starterFile{name: "compose.yaml.tmpl", content: fmt.Sprintf(starterCompose, id)}
	manifest := starterFile{name: "preset.yaml", content: fmt.Sprintf(starterManifest, id)}
	if err := createStarter(root, id, []starterFile{compose, manifest}); err != nil {
		return nil, fmt.Errorf("cannot initialize preset %q in %q: %w", id, dir, err)
	}
	return []string{manifest.name, compose.name}, nil
}

type starterFile struct {
	name    string
	content string
}

func createStarter(root *os.Root, id string, files []starterFile) (err error) {
	if err := root.Mkdir(id, 0o700); err != nil {
		return err
	}
	info, err := root.Lstat(id)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("preset directory %q changed while creating it", id)
	}
	target, err := root.OpenRoot(id)
	if err != nil {
		return errors.Join(err, removeCreatedEntry(root, id, info))
	}

	created := make(map[string]os.FileInfo, len(files))
	defer func() {
		if err != nil {
			for name, info := range created {
				err = errors.Join(err, removeCreatedEntry(target, name, info))
			}
		}
		_ = target.Close()
		if err != nil {
			err = errors.Join(err, removeCreatedEntry(root, id, info))
		}
	}()
	if opened, err := target.Stat("."); err != nil || !os.SameFile(info, opened) {
		return fmt.Errorf("preset directory %q changed while opening it", id)
	}

	for _, entry := range files {
		file, err := target.OpenFile(entry.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		fileInfo, err := file.Stat()
		if err != nil {
			return errors.Join(err, file.Close())
		}
		created[entry.name] = fileInfo
		_, err = io.WriteString(file, entry.content)
		if err := errors.Join(err, file.Close()); err != nil {
			return err
		}
	}
	if current, err := root.Lstat(id); err != nil || !os.SameFile(info, current) {
		return fmt.Errorf("preset directory %q changed while writing files", id)
	}
	return nil
}

// Rollback only removes entries created by this invocation and never removes a tree.
func removeCreatedEntry(root *os.Root, name string, created os.FileInfo) error {
	current, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if os.SameFile(current, created) {
		return root.Remove(name)
	}
	return nil
}
