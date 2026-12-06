package add

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"rdt/internal/preset"
)

// ValidatePreset checks a preset independently of any project.
func ValidatePreset(id, presetDir string, overrides map[string]string) error {
	result, err := preset.Render(id, presetDir, overrides)
	if err != nil {
		return err
	}
	_, err = validateFragment(result.Compose)
	return safeComposeError(err, result.HasSecrets)
}

func Run(path, id, presetDir string, overrides map[string]string, dryRun bool, output io.Writer) error {
	result, err := preset.Render(id, presetDir, overrides)
	if err != nil {
		return err
	}
	path = filepath.Clean(path)
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("open Compose project directory: %w", err)
	}
	defer root.Close()
	name := filepath.Base(path)
	original, info, err := readCompose(root, name)
	if err != nil {
		return err
	}
	merged, edits, err := mergeCompose(original, result.Compose)
	if err != nil {
		return safeComposeError(err, result.HasSecrets)
	}
	if err := checkArtifacts(root, name, result.Files); err != nil {
		return err
	}
	if dryRun {
		var diff bytes.Buffer
		writeDiff(&diff, name, original, edits, info != nil, result.HasSecrets)
		for _, file := range result.Files {
			writeDiff(&diff, file.Path, nil, []insertion{{0, file.Data}}, false, result.HasSecrets)
		}
		_, err := io.Copy(output, &diff)
		return err
	}

	return apply(root, name, original, info, merged, result.Files, result.HasSecrets)
}

func safeComposeError(err error, secret bool) error {
	if err != nil && secret {
		return errors.New("cannot process Compose for a secret-bearing preset")
	}
	return err
}

func readCompose(root *os.Root, name string) ([]byte, os.FileInfo, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("inspect Compose: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New("expected a regular file at the Compose path")
	}
	data, err := root.ReadFile(name)
	if err != nil {
		return nil, nil, fmt.Errorf("read Compose: %w", err)
	}
	return data, info, nil
}
