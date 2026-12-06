package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"rdt/internal/add"
)

const usage = `Usage:
  rdt add <preset> [--preset-dir <dir>] [-f <compose-file>] [--base <base-file>] [--set key=value]... [--dry-run]
  rdt preset list [--preset-dir <dir>]
  rdt preset show <preset> [--preset-dir <dir>]
  rdt preset validate <preset> [--set key=value]... [--preset-dir <dir>]
  rdt compose override <service> --base <base-file> -f <override-file> [--image <ref>] [--clear-ports] [--dry-run]`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "rdt:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "compose" {
		return runCompose(args[1:], out)
	}

	if len(args) > 1 && args[0] == "preset" {
		switch args[1] {
		case "list", "show":
			return runPresetDiscovery(args[1:], out)
		}
	}

	command := "add"
	if len(args) > 0 && args[0] == "preset" {
		command = "validate"
		args = args[1:]
	}

	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, usage)
		return err
	}
	if len(args) < 2 || args[0] != command {
		return errors.New("expected a command and preset. " + usage)
	}
	if args[1] == "--help" || args[1] == "-h" {
		_, err := fmt.Fprintln(out, usage)
		return err
	}

	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	// flag diagnostics include raw arguments, which can contain secrets.
	flags.SetOutput(io.Discard)
	presetDir := flags.String("preset-dir", "", "local preset catalog")
	paths := add.ComposeFiles{Output: "compose.yaml"}
	var dryRun bool
	if command == "add" {
		flags.StringVar(&paths.Output, "f", paths.Output, "path to the Compose output file")
		flags.StringVar(&paths.Base, "base", "", "existing Compose file to check before writing an override")
		flags.BoolVar(&dryRun, "dry-run", false, "show the proposed diff")
	}

	overrides := make(map[string]string)
	var overrideErr error
	flags.Func("set", "override a parameter with key=value", func(input string) error {
		key, value, ok := strings.Cut(input, "=")
		if !ok || key == "" {
			overrideErr = errors.New("--set expects key=value")
			return overrideErr
		}
		overrides[key] = value
		return nil
	})

	if err := flags.Parse(args[2:]); err != nil {
		if overrideErr != nil {
			return overrideErr
		}
		if errors.Is(err, flag.ErrHelp) {
			_, err = fmt.Fprintln(out, usage)
			return err
		}
		return errors.New("invalid " + command + " flags. " + usage)
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments. " + usage)
	}

	if command == "validate" {
		if err := add.ValidatePreset(args[1], *presetDir, overrides); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "Preset %q is valid.\n", args[1])
		return err
	}

	if paths.Output == "" {
		return errors.New("empty Compose path. " + usage)
	}
	var baseSet, outputSet bool
	flags.Visit(func(f *flag.Flag) {
		baseSet = baseSet || f.Name == "base"
		outputSet = outputSet || f.Name == "f"
	})
	if baseSet && (paths.Base == "" || !outputSet) {
		return errors.New("--base requires an existing Compose path and an explicit -f override path")
	}

	return add.Run(paths, args[1], *presetDir, overrides, dryRun, out)
}
