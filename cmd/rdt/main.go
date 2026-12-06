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

const usage = "Usage: rdt add <preset> [--preset-dir <dir>] [-f <compose-file>] [--set key=value]... [--dry-run]"

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "rdt:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, usage)
		return err
	}
	if len(args) < 2 || args[0] != "add" {
		return errors.New("expected an add command. " + usage)
	}
	if args[1] == "--help" || args[1] == "-h" {
		_, err := fmt.Fprintln(out, usage)
		return err
	}

	flags := flag.NewFlagSet("rdt add", flag.ContinueOnError)
	// flag diagnostics include raw arguments, which can contain secrets.
	flags.SetOutput(io.Discard)
	presetDir := flags.String("preset-dir", "", "local preset catalog")
	compose := flags.String("f", "compose.yaml", "path to the Compose file")
	dryRun := flags.Bool("dry-run", false, "show the proposed diff")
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
		return errors.New("invalid add flags. " + usage)
	}
	if flags.NArg() != 0 || *compose == "" {
		return errors.New("unexpected arguments or empty Compose path. " + usage)
	}
	return add.Run(*compose, args[1], *presetDir, overrides, *dryRun, out)
}
