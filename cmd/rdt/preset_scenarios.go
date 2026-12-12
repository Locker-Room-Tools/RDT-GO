package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"rdt/internal/add"
	"rdt/internal/preset"
)

const presetTestUsage = "Usage: rdt preset test <id> [--preset-dir <dir>] [--bundle <file>]"

func runPresetTest(args []string) (commandResult, error) {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		return helpResult{presetTestUsage}, nil
	}
	if len(args) == 0 || !preset.ValidID(args[0]) {
		return nil, invalidArguments("expected an unqualified preset ID. " + presetTestUsage)
	}
	id := args[0]
	flags := flag.NewFlagSet("preset test", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dir := flags.String("preset-dir", "", "local preset catalog")
	var path string
	flags.Func("bundle", "test a bundle and all profiles", func(value string) error {
		if path != "" || strings.TrimSpace(value) == "" {
			return errors.New("expected one bundle file")
		}
		path = value
		return nil
	})
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{presetTestUsage}, nil
		}
		return nil, invalidArguments("invalid preset test arguments. " + presetTestUsage)
	}
	result := presetTestResult{Valid: true, Preset: id, Scenarios: 1}
	if path == "" {
		if err := add.ValidatePreset(id, *dir, nil); err != nil {
			return nil, err
		}
		return result, nil
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, invalidArguments("expected a regular bundle file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, invalidArguments("cannot open bundle file")
	}
	defer file.Close()
	result.Profiles, err = add.ValidatePresetScenarios(file, *dir, id)
	if err != nil {
		return nil, err
	}
	result.Scenarios += len(result.Profiles)
	return result, nil
}

type presetTestResult struct {
	Preset    string   `json:"preset"`
	Valid     bool     `json:"valid"`
	Scenarios int      `json:"scenarios"`
	Profiles  []string `json:"profiles,omitempty"`
}

func (r presetTestResult) writeText(out io.Writer) error {
	if len(r.Profiles) == 0 {
		_, err := fmt.Fprintf(out, "Preset %q passed 1 scenario.\n", r.Preset)
		return err
	}
	_, err := fmt.Fprintf(out, "Preset %q passed %d scenarios (base + %s).\n", r.Preset, r.Scenarios, strings.Join(r.Profiles, ", "))
	return err
}
