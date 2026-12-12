package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"rdt/internal/add"
)

func runComposeLint(args []string, jsonMode bool) (commandResult, error) {
	flags := flag.NewFlagSet("compose lint", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	format := flags.String("format", "text", "text or sarif")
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

	if *format != "text" && *format != "sarif" {
		return nil, invalidArguments("compose lint format must be text or sarif")
	}
	if *format == "sarif" {
		if jsonMode {
			return nil, invalidArguments("compose lint --format sarif cannot be combined with --json")
		}
		for i, file := range files {
			local, ok := sarifPath(file)
			if !ok {
				return nil, invalidArguments("SARIF requires paths within the working directory")
			}
			files[i] = local
		}
		root, err := os.OpenRoot(".")
		if err != nil {
			return nil, errors.New("cannot open the working directory for SARIF")
		}
		defer root.Close()
		findings, err := add.LintComposeIn(root, files)
		return composeLintResult{Findings: findings, sarif: true}, err
	}

	findings, err := add.LintCompose(files)
	return composeLintResult{Findings: findings}, err
}

type composeLintResult struct {
	sarif    bool
	Findings []add.LintFinding `json:"findings"`
}

func (result composeLintResult) writeText(out io.Writer) error {
	if result.sarif {
		return writeSARIF(out, result.Findings)
	}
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
