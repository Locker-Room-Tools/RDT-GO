package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"rdt/internal/add"
)

func runComposeLint(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("compose lint", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var files []string
	flags.Func("f", "Compose file", func(path string) error {
		if path == "" {
			return errors.New("expected a non-empty Compose file path")
		}
		files = append(files, path)
		return nil
	})
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{usage}, nil
		}
		return nil, invalidArguments("invalid compose lint flags. " + usage)
	}
	if flags.NArg() != 0 || len(files) == 0 {
		return nil, invalidArguments("compose lint requires an explicit -f path. " + usage)
	}

	findings, err := add.LintCompose(files)
	return composeLintResult{Findings: findings}, err
}

type composeLintResult struct {
	Findings []add.LintFinding `json:"findings"`
}

func (result composeLintResult) writeText(out io.Writer) error {
	if len(result.Findings) == 0 {
		_, err := fmt.Fprintln(out, "No Compose lint findings.")
		return err
	}
	for _, finding := range result.Findings {
		location := finding.Location
		message := finding.Message
		if related := finding.Related; related != nil {
			message += fmt.Sprintf(" See %q:%d:%d.", related.File, related.Line, related.Column)
		}
		if _, err := fmt.Fprintf(out, "%q:%d:%d: %s [%s] %s\n", location.File, location.Line, location.Column, finding.Severity, finding.Code, message); err != nil {
			return err
		}
	}
	return nil
}
