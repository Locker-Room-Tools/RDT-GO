package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type settings struct {
	projectDir string
	presetDir  string
}

func main() {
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

	projectDir, err := resolveDir(*project)
	if err != nil {
		return settings{}, fmt.Errorf("project directory: %w", err)
	}
	var presetDir string
	if *catalog != "" {
		presetDir, err = resolveDir(*catalog)
		if err != nil {
			return settings{}, fmt.Errorf("preset directory: %w", err)
		}
	}
	return settings{projectDir, presetDir}, nil
}

func resolveDir(path string) (string, error) {
	if path == "" {
		return "", errors.New("directory path is empty")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("path must point to a directory")
	}
	return resolved, nil
}
