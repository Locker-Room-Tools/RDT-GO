package preset

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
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
	return InitStarter(id, dir, "standalone", "")
}

// InitStarter publishes a complete starter with the same atomic rename for every type.
func InitStarter(id, dir, kind, provider string) ([]string, error) {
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

	manifestText, composeText, err := starterSources(id, dir, kind, provider)
	if err != nil {
		return nil, err
	}
	compose := starterFile{name: "compose.yaml.tmpl", content: composeText}
	manifest := starterFile{name: "preset.yaml", content: manifestText}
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
	switch runtime.GOOS {
	case "linux", "android", "darwin", "ios", "windows":
	default:
		return errors.ErrUnsupported
	}
	stageName := ".rdt-preset-" + rand.Text()
	if err := root.Mkdir(stageName, 0o700); err != nil {
		return err
	}
	info, err := root.Lstat(stageName)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("preset staging path changed while creating it")
	}
	stage, err := root.OpenRoot(stageName)
	if err != nil {
		return errors.Join(err, cleanupStarterStage(root, stageName, info))
	}
	defer stage.Close()
	if opened, err := stage.Stat("."); err != nil || !os.SameFile(info, opened) {
		return errors.New("preset staging directory changed while opening it")
	}
	defer func() {
		cleanupErr := cleanupStarterStage(root, stageName, info)
		if err != nil {
			err = errors.Join(err, cleanupErr)
		}
	}()

	// The completed directory is renamed out of this private staging directory.
	// Its source and destination parent directories stay anchored by open handles.
	const pending = "preset"
	if err := stage.Mkdir(pending, 0o700); err != nil {
		return err
	}
	created := make([]string, 0, len(files))
	defer func() {
		if err == nil {
			return
		}
		for _, name := range created {
			err = errors.Join(err, stage.Remove(name))
		}
		err = errors.Join(err, stage.Remove(pending))
	}()

	for _, entry := range files {
		name := filepath.Join(pending, entry.name)
		file, err := stage.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		created = append(created, name)
		_, err = io.WriteString(file, entry.content)
		if err := errors.Join(err, file.Close()); err != nil {
			return err
		}
	}
	return publishStarter(stage, pending, root, id)
}

func cleanupStarterStage(root *os.Root, name string, expected os.FileInfo) error {
	parent, err := root.Open(".")
	if err != nil {
		return err
	}
	defer parent.Close()
	current, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !current.IsDir() || !os.SameFile(expected, current) {
		return nil
	}
	err = removeStarterDirectory(parent, name, expected)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func publishStarter(source *os.Root, name string, catalog *os.Root, id string) error {
	from, err := source.Open(".")
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := catalog.Open(".")
	if err != nil {
		return err
	}
	defer to.Close()
	return renameStarterNoReplace(from, name, to, id)
}
