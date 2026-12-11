package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"rdt/internal/add"
)

const undoUsage = "Usage: rdt [--json] undo [-f <compose-file>] [--dry-run]"

func runUndo(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("undo", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	target := flags.String("f", "", "Compose file to undo")
	dryRun := flags.Bool("dry-run", false, "show the redacted inverse without applying it")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{undoUsage}, nil
		}
		return nil, invalidArguments(undoUsage)
	}
	if flags.NArg() != 0 {
		return nil, invalidArguments(undoUsage)
	}
	emptyTarget := false
	flags.Visit(func(f *flag.Flag) {
		emptyTarget = emptyTarget || f.Name == "f" && *target == ""
	})
	if emptyTarget {
		return nil, invalidArguments(undoUsage)
	}
	result, err := add.Undo(*target, *dryRun)
	if err != nil && result.Status != add.Applied {
		return nil, err
	}
	return undoResult{result}, err
}

type undoResult struct {
	add.UndoResult
}

func (r undoResult) writeText(out io.Writer) error {
	if r.Status == add.Planned {
		_, err := io.WriteString(out, r.Diff)
		return err
	}
	if _, err := fmt.Fprintf(out, "Undid history entry %d for %q.\n", r.OperationID, r.Files[0].Path); err != nil {
		return err
	}
	for _, file := range r.Files[1:] {
		if _, err := fmt.Fprintf(out, "Removed companion %q.\n", file.Path); err != nil {
			return err
		}
	}
	return nil
}
