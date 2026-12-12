package main

import (
	"path/filepath"
	"runtime"
	"strings"

	"rdt/internal/add"
)

func composeLaunchCommand(paths add.ComposeFiles) string {
	return composeFileCommand("docker compose", paths)
}

func composeFileCommand(prefix string, paths add.ComposeFiles) string {
	command := []string{prefix}
	for _, path := range []string{paths.Base, paths.Output} {
		if path == "" {
			continue
		}
		path = filepath.Clean(path)
		if path == "-" {
			// Compose treats a bare hyphen as stdin.
			path = "." + string(filepath.Separator) + path
		}
		command = append(command, "-f", quoteComposePath(path, runtime.GOOS == "windows"))
	}
	return strings.Join(command, " ")
}

func quoteComposePath(path string, powerShell bool) string {
	if powerShell {
		path = strings.NewReplacer("'", "''", "‘", "‘‘", "’", "’’").Replace(path)
	} else {
		path = strings.ReplaceAll(path, "'", "'\\''")
	}
	return "'" + path + "'"
}
