package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"rdt/internal/diagnostics"
	"rdt/internal/projecterror"
)

func runComposeCheck(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("compose check", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var files []string
	flags.Func("f", "Compose file in merge order", func(path string) error {
		files = append(files, path)
		return nil
	})
	var envFile string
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
		return nil, invalidArguments("invalid compose check flags. " + usage)
	}
	if flags.NArg() != 0 {
		return nil, invalidArguments("unexpected positional arguments. " + usage)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	result, err := diagnostics.CheckCompose(ctx, files, envFile)
	var failure *projecterror.Error
	if errors.As(err, &failure) && failure.Kind == projecterror.InvalidArguments {
		return nil, err
	}
	return composeCheckResult{result}, err
}

type composeCheckResult struct {
	diagnostics.CheckResult
}

func (composeCheckResult) writeText(out io.Writer) error {
	_, err := fmt.Fprintln(out, "Compose configuration is valid.")
	return err
}
