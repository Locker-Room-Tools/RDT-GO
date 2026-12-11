package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"rdt/internal/add"
)

const historyShowUsage = "Usage: rdt [--json] history show <id> [-f <compose-file>]"

const historyUsage = "Usage: rdt [--json] history [-f <compose-file>]\n" + historyShowUsage

func runHistory(args []string) (commandResult, error) {
	if len(args) > 0 && args[0] == "show" {
		return runHistoryShow(args[1:])
	}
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

func runHistoryShow(args []string) (commandResult, error) {
	if len(args) == 0 {
		return nil, invalidArguments(historyShowUsage)
	}
	if args[0] == "-h" || args[0] == "--help" {
		return helpResult{historyShowUsage}, nil
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || id < 1 {
		return nil, invalidArguments(historyShowUsage)
	}
	flags := flag.NewFlagSet("history show", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	target := flags.String("f", defaultComposePath, "Compose file in the project directory")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{historyShowUsage}, nil
		}
		return nil, invalidArguments(historyShowUsage)
	}
	if flags.NArg() != 0 || *target == "" {
		return nil, invalidArguments(historyShowUsage)
	}
	result, err := add.HistoryShow(filepath.Dir(*target), id)
	if err != nil {
		return nil, err
	}
	return historyShowResult{result}, nil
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

type historyShowResult struct {
	add.HistoryShowResult
}

func (r historyShowResult) writeText(out io.Writer) error {
	entry := r.Entry
	eligibility := "ineligible"
	if r.UndoEligible {
		eligibility = "eligible"
	}
	_, err := fmt.Fprintf(out, "%d  %s  %s  %s  %q\nFiles %d\nUndo %s. %s.\nHistory directory %q\n",
		entry.ID, entry.Time.Format(time.RFC3339), entry.Status, entry.Operation, entry.Target,
		entry.FileCount, eligibility, r.UndoReason, r.StateDir)
	return err
}
