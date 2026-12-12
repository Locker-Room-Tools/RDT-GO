package main

import (
	"errors"
	"flag"
	"io"

	"rdt/internal/add"
)

type bundleExportResult struct {
	Bundle string `json:"bundle"`
}

func (r bundleExportResult) writeText(out io.Writer) error {
	_, err := io.WriteString(out, r.Bundle)
	return err
}

func runBundleExport(args []string) (commandResult, error) {
	flags := flag.NewFlagSet("bundle export", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var path string
	flags.Func("f", "Compose file", func(value string) error {
		if path != "" || value == "" {
			return errors.New("expected one nonempty path")
		}
		path = value
		return nil
	})
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{bundleUsage}, nil
		}
		return nil, invalidArguments("invalid bundle export flags. " + bundleUsage)
	}
	if path == "" || flags.NArg() != 0 {
		return nil, invalidArguments("bundle export requires one -f path. " + bundleUsage)
	}
	requests, err := add.ExportBundle(path)
	if err != nil {
		return nil, &add.Failure{Kind: add.ProjectFailure, Err: err}
	}
	data, err := add.MarshalBundle(requests)
	if err != nil {
		return nil, &add.Failure{Kind: add.ProjectFailure, Err: errors.New("the project cannot be represented as a standalone bundle")}
	}
	return bundleExportResult{Bundle: string(data)}, nil
}
