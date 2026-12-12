package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"rdt/internal/add"
	"rdt/internal/preset"
)

const presetInitUsage = "Usage: rdt preset init <id> --preset-dir <dir>"

func runPresetInit(args []string) (commandResult, error) {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		return helpResult{presetInitUsage}, nil
	}
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return nil, invalidArguments("expected a preset ID. " + presetInitUsage)
	}
	id := args[0]
	flags := flag.NewFlagSet("preset init", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dir := flags.String("preset-dir", "", "existing local preset catalog")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{presetInitUsage}, nil
		}
		return nil, invalidArguments("invalid init flags. " + presetInitUsage)
	}
	if flags.NArg() != 0 {
		return nil, invalidArguments("unexpected positional arguments. " + presetInitUsage)
	}
	if strings.TrimSpace(*dir) == "" {
		return nil, invalidArguments("--preset-dir is required. " + presetInitUsage)
	}
	files, err := preset.Init(id, *dir)
	if err != nil {
		return nil, &add.Failure{Kind: add.CatalogFailure, Err: err}
	}
	return presetInitResult{Preset: id, Directory: filepath.Join(*dir, id), Files: files}, nil
}

type presetInitResult struct {
	Preset    string   `json:"preset"`
	Directory string   `json:"directory"`
	Files     []string `json:"files"`
}

func (r presetInitResult) writeText(out io.Writer) error {
	_, err := fmt.Fprintf(out, "Created preset %q in %q with %s.\n", r.Preset, r.Directory, strings.Join(r.Files, " and "))
	return err
}
