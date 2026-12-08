package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"rdt/scripts"
)

const uninstallUsage = "Usage: rdt uninstall <rdt|rdt-mcp|rdt-grpc|all> [--bin-dir <dir>]"

func runUninstall(args []string) (commandResult, error) {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return helpResult{uninstallUsage}, nil
	}
	if len(args) == 0 {
		return nil, invalidArguments(uninstallUsage)
	}
	component := args[0]
	switch component {
	case "rdt", "rdt-mcp", "rdt-grpc", "all":
	default:
		return nil, invalidArguments(uninstallUsage)
	}

	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	binDir := flags.String("bin-dir", "", "portable installation directory")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{uninstallUsage}, nil
		}
		return nil, invalidArguments(uninstallUsage)
	}
	if flags.NArg() != 0 || (flags.NFlag() != 0 && *binDir == "") {
		return nil, invalidArguments(uninstallUsage)
	}

	output, err := scripts.Uninstall(component, *binDir)
	message := strings.TrimSpace(string(output))
	if err != nil {
		if message != "" {
			return nil, errors.New(message)
		}
		return nil, fmt.Errorf("uninstall: %w", err)
	}
	return uninstallResult{Message: message}, nil
}

type uninstallResult struct {
	Message string `json:"message"`
}

func (r uninstallResult) writeText(out io.Writer) error {
	_, err := fmt.Fprintln(out, r.Message)
	return err
}
