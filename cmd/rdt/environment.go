package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"rdt/internal/add"
)

func runComposeEnv(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("compose env", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var files []string
	var options add.EnvironmentOptions
	flags.Func("f", "Compose file in merge order", func(path string) error {
		files = append(files, path)
		return nil
	})
	flags.BoolVar(&options.WriteExample, "write-example", false, "append missing entries to .env.example")
	flags.Func("generate", "generate a value for a required variable in .env", func(name string) error {
		options.Generate = append(options.Generate, name)
		return nil
	})
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{usage}, nil
		}
		return nil, invalidArguments("invalid compose env flags. " + usage)
	}
	if flags.NArg() != 0 {
		return nil, invalidArguments("unexpected positional arguments. " + usage)
	}

	result, err := add.PrepareEnvironment(files, options)
	if err != nil && result.File == "" {
		return nil, err
	}
	return composeEnvResult{result}, err
}

type composeEnvResult struct {
	add.EnvironmentResult
}

func (r composeEnvResult) writeText(out io.Writer) error {
	if r.File == "" {
		if len(r.Required) == 0 {
			return nil
		}
		_, err := fmt.Fprintln(out, strings.Join(r.Required, "\n"))
		return err
	}
	if len(r.Added) == 0 {
		_, err := fmt.Fprintln(out, "No changes to", r.File)
		return err
	}
	_, err := fmt.Fprintf(out, "Added to %s: %s\n", r.File, strings.Join(r.Added, ", "))
	return err
}
