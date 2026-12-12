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

const presetInitUsage = "Usage: rdt preset init <id> --preset-dir <dir> [--type standalone|provider|consumer] [--provider <id>]"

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
	kind := flags.String("type", "standalone", "starter type")
	var provider string
	flags.Func("provider", "provider preset ID", func(value string) error {
		if provider != "" || !preset.ValidID(value) {
			return errors.New("expected one local provider ID")
		}
		provider = value
		return nil
	})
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
	if *kind != "standalone" && *kind != "provider" && *kind != "consumer" {
		return nil, invalidArguments("expected --type standalone, provider or consumer")
	}
	if provider != "" && *kind != "consumer" {
		return nil, invalidArguments("--provider requires a local preset ID and --type consumer")
	}
	files, err := preset.InitStarter(id, *dir, *kind, provider)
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
