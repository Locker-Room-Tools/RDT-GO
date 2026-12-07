package add

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ResolveDirectory checks a directory configured by the process owner.
func ResolveDirectory(path string) (string, error) {
	if path == "" {
		return "", errors.New("directory path is empty")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("path must point to a directory")
	}
	return resolved, nil
}

// ComposeFilesInDirectory accepts only file names within the configured directory.
func ComposeFilesInDirectory(projectDir, composeFile, baseFile string) (ComposeFiles, error) {
	paths := ComposeFiles{}
	if composeFile == "" {
		if baseFile != "" {
			return paths, errors.New("base_file requires an explicit compose_file")
		}
		composeFile = "compose.yaml"
	}

	if !composeFileName(composeFile) || (baseFile != "" && !composeFileName(baseFile)) {
		return paths, errors.New("use only file names in the configured project directory for Compose paths")
	}
	paths.Output = filepath.Join(projectDir, composeFile)
	if baseFile != "" {
		paths.Base = filepath.Join(projectDir, baseFile)
	}
	return paths, nil
}

func composeFileName(name string) bool {
	return name != "." && filepath.IsLocal(name) && !strings.ContainsAny(name, `/\`)
}
