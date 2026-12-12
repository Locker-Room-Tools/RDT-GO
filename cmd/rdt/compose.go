package main

import (
	"errors"
	"flag"
	"io"

	"rdt/internal/add"
)

func runCompose(args []string, jsonMode bool) (commandResult, error) {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return helpResult{usage}, nil
	}
	if len(args) > 0 && args[0] == "lint" {
		return runComposeLint(args[1:], jsonMode)
	}
	if len(args) > 0 && args[0] == "check" {
		return runComposeCheck(args[1:])
	}
	if len(args) > 0 && args[0] == "diagnose" {
		return runComposeDiagnose(args[1:])
	}
	if len(args) > 0 && args[0] == "cleanup-preview" {
		return runComposeCleanupPreview(args[1:])
	}
	if len(args) > 0 && args[0] == "env" {
		return runComposeEnv(args[1:])
	}
	if len(args) > 0 && args[0] == "status" {
		return runComposeStatus(args[1:])
	}
	if len(args) > 0 && args[0] == "graph" {
		return runComposeGraph(args[1:])
	}
	if len(args) > 0 && args[0] == "image-updates" {
		return runComposeImageUpdates(args[1:])
	}
	if len(args) > 0 && args[0] == "image-digests" {
		return runComposeImageDigests(args[1:])
	}
	if len(args) < 2 || args[0] != "override" {
		return nil, invalidArguments("expected compose override and a service name. " + usage)
	}
	if args[1] == "--help" || args[1] == "-h" {
		return helpResult{usage}, nil
	}

	flags := flag.NewFlagSet("compose override", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var paths add.ComposeFiles
	var changes add.ServiceOverride
	flags.StringVar(&paths.Base, "base", "", "existing base Compose file")
	flags.StringVar(&paths.Output, "f", "", "Compose override output file")
	flags.StringVar(&changes.Image, "image", "", "set the service image")
	flags.BoolVar(&changes.ClearPorts, "clear-ports", false, "remove published ports")
	flags.BoolVar(&changes.Replace, "replace", false, "replace explicitly defined override fields")
	dryRun := flags.Bool("dry-run", false, "show the proposed diff")

	if err := flags.Parse(args[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{usage}, nil
		}
		return nil, invalidArguments("invalid compose override flags. " + usage)
	}
	if flags.NArg() != 0 {
		return nil, invalidArguments("unexpected positional arguments. " + usage)
	}

	var imageSet bool
	flags.Visit(func(f *flag.Flag) { imageSet = imageSet || f.Name == "image" })
	if imageSet && changes.Image == "" {
		return nil, invalidArguments("--image requires an image reference")
	}

	return mutationResult(add.OverrideService(paths, args[1], changes, *dryRun))
}
