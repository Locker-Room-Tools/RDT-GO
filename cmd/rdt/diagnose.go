package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"rdt/internal/diagnostics"
)

func runComposeDiagnose(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("compose diagnose", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var files []string
	var envFile string
	flags.Func("f", "Compose file in merge order", func(path string) error {
		files = append(files, path)
		return nil
	})
	flags.Func("env-file", "Compose environment file", func(path string) error {
		if envFile != "" || path == "" {
			return errors.New("expected one non-empty environment file")
		}
		envFile = path
		return nil
	})
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{usage}, nil
		}
		return nil, invalidArguments("invalid compose diagnose flags. " + usage)
	}
	if flags.NArg() != 0 {
		return nil, invalidArguments("unexpected positional arguments. " + usage)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	checks, err := diagnostics.DiagnoseCompose(ctx, files, envFile)
	if len(checks) == 0 {
		return nil, err
	}
	return composeDiagnostics{Checks: checks}, err
}

type composeDiagnostics struct {
	Checks []diagnostics.DiagnosticCheck `json:"checks"`
}

func (r composeDiagnostics) writeText(out io.Writer) error {
	for _, check := range r.Checks {
		if _, err := fmt.Fprintf(out, "%s [%s] %s\n", check.Name, check.Status, check.Message); err != nil {
			return err
		}
		for _, finding := range check.Findings {
			if _, err := fmt.Fprintln(out, "  "+finding); err != nil {
				return err
			}
		}
	}
	return nil
}
