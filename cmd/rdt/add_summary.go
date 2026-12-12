package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"rdt/internal/add"
)

func appliedAdd(change add.ChangeResult, paths add.ComposeFiles, names []string, launch bool) changeResult {
	r := changeResult{ChangeResult: change, paths: paths}
	if launch {
		r.launchCommand = composeLaunchCommand(paths)
	} else {
		r.added = names
	}
	return r
}

func (r changeResult) summary() string {
	var out strings.Builder
	fmt.Fprintln(&out, "Added", strings.Join(r.added, ", "))
	for _, file := range r.Files {
		action := "Created"
		if file.Action == "update" {
			action = "Updated"
		}
		fmt.Fprintf(&out, "%s %q\n", action, filepath.Join(r.ProjectDir, file.Path))
	}

	files := []string{r.paths.Output}
	if r.paths.Base != "" {
		files = []string{r.paths.Base, r.paths.Output}
	}
	// The write has committed. An optional environment scan must not turn it into a failure.
	env, err := add.PrepareEnvironment(files, add.EnvironmentOptions{})
	next := composeFileCommand("rdt compose check", r.paths)
	switch {
	case err != nil:
		fmt.Fprintln(&out, "Could not determine required environment variables.")
		next = composeFileCommand("rdt compose env", r.paths)
	case len(env.Required) > 0:
		fmt.Fprintln(&out, "Required environment variables")
		for _, name := range env.Required {
			fmt.Fprintln(&out, " ", name)
		}
		next = composeFileCommand("rdt compose env", r.paths) + " --write-example"
	}
	if strings.IndexFunc(next, unicode.IsControl) < 0 {
		fmt.Fprintln(&out, "Next step\n ", next)
	}
	return out.String()
}
