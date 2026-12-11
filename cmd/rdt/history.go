package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"rdt/internal/add"
)

const historyUsage = "Usage: rdt [--json] history [-f <compose-file>]"

func runHistory(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("history", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	target := flags.String("f", defaultComposePath, "Compose file in the project directory")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{historyUsage}, nil
		}
		return nil, invalidArguments(historyUsage)
	}
	if flags.NArg() != 0 || *target == "" {
		return nil, invalidArguments(historyUsage)
	}
	result, err := add.History(filepath.Dir(*target))
	if err != nil {
		return nil, err
	}
	return historyResult{result}, nil
}

type historyResult struct {
	add.HistoryResult
}

func (r historyResult) writeText(out io.Writer) error {
	var text strings.Builder
	if len(r.Entries) == 0 {
		text.WriteString("No project history.\n")
	}
	for _, entry := range r.Entries {
		fmt.Fprintf(&text, "%d  %s  %s  %s  %q\n", entry.ID, entry.Time.Format(time.RFC3339), entry.Status, entry.Operation, entry.Target)
	}
	fmt.Fprintf(&text, "History directory %q\n", r.StateDir)
	_, err := io.WriteString(out, text.String())
	return err
}
