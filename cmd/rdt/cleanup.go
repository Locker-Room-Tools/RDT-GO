package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"rdt/internal/add"
)

func runComposeCleanupPreview(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("compose cleanup-preview", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var files []string
	flags.Func("f", "Compose file in merge order", func(path string) error {
		files = append(files, path)
		return nil
	})
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{usage}, nil
		}
		return nil, invalidArguments("invalid compose cleanup-preview flags. " + usage)
	}
	if flags.NArg() != 0 {
		return nil, invalidArguments("unexpected positional arguments. " + usage)
	}

	result, err := add.PreviewCleanup(files)
	if err != nil {
		return nil, err
	}
	return cleanupPreviewResult{result}, nil
}

type cleanupPreviewResult struct {
	add.CleanupPreview
}

func (r cleanupPreviewResult) writeText(out io.Writer) error {
	if len(r.Files) == 0 && len(r.Environment) == 0 {
		_, err := fmt.Fprintln(out, "No cleanup candidates in the supplied Compose project.")
		return err
	}
	if _, err := fmt.Fprintln(out, "Cleanup candidates for manual review:"); err != nil {
		return err
	}
	for _, path := range r.Files {
		if _, err := fmt.Fprintf(out, "  File %q\n", path); err != nil {
			return err
		}
	}
	for _, entry := range r.Environment {
		if _, err := fmt.Fprintf(out, "  Variable %s in %q\n", entry.Name, entry.File); err != nil {
			return err
		}
	}
	return nil
}
