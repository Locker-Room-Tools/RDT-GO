package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"rdt/internal/add"
	"rdt/internal/version"
)

type settings struct {
	projectDir string
	presetDir  string
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Fprintf(os.Stdout, "rdt-mcp %s\n", version.Value)
		return
	}

	if err := run(os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "rdt-mcp:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	config, err := parseSettings(args, out)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}

	return newServer(config).Run(context.Background(), &mcp.StdioTransport{MaxLineLength: 256 * 1024})
}

func parseSettings(args []string, out io.Writer) (settings, error) {
	flags := flag.NewFlagSet("rdt-mcp", flag.ContinueOnError)
	flags.SetOutput(out)
	project := flags.String("project-dir", ".", "directory containing the Compose files to preview")
	catalog := flags.String("preset-dir", "", "explicit local catalog directory (default: built-in catalog)")
	if err := flags.Parse(args); err != nil {
		return settings{}, err
	}
	if flags.NArg() != 0 {
		return settings{}, errors.New("unexpected positional arguments")
	}

	projectDir, err := add.ResolveDirectory(*project)
	if err != nil {
		return settings{}, fmt.Errorf("project directory: %w", err)
	}
	var presetDir string
	if *catalog != "" {
		presetDir, err = add.ResolveDirectory(*catalog)
		if err != nil {
			return settings{}, fmt.Errorf("preset directory: %w", err)
		}
	}
	return settings{projectDir, presetDir}, nil
}
