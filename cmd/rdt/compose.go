package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"rdt/internal/add"
)

func runCompose(args []string, out io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, usage)
		return err
	}
	if len(args) < 2 || args[0] != "override" {
		return errors.New("expected compose override and a service name. " + usage)
	}
	if args[1] == "--help" || args[1] == "-h" {
		_, err := fmt.Fprintln(out, usage)
		return err
	}

	flags := flag.NewFlagSet("compose override", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var paths add.ComposeFiles
	var changes add.ServiceOverride
	flags.StringVar(&paths.Base, "base", "", "existing base Compose file")
	flags.StringVar(&paths.Output, "f", "", "Compose override output file")
	flags.StringVar(&changes.Image, "image", "", "set the service image")
	flags.BoolVar(&changes.ClearPorts, "clear-ports", false, "remove published ports")
	dryRun := flags.Bool("dry-run", false, "show the proposed diff")

	if err := flags.Parse(args[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, err := fmt.Fprintln(out, usage)
			return err
		}
		return errors.New("invalid compose override flags. " + usage)
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments. " + usage)
	}

	var imageSet bool
	flags.Visit(func(f *flag.Flag) { imageSet = imageSet || f.Name == "image" })
	if imageSet && changes.Image == "" {
		return errors.New("--image requires an image reference")
	}

	return add.OverrideService(paths, args[1], changes, *dryRun, out)
}
