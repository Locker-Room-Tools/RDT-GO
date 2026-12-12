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

const bundleUsage = `Usage:
  rdt bundle export -f <compose-file>
  rdt bundle verify <file> [-f <compose-file>] [--preset-dir <dir>] [--profile <name>]
  rdt bundle plan <file> [-f <compose-file>] [--preset-dir <dir>] [--profile <name>] [--check] [--diff]
  rdt bundle apply <file> [-f <compose-file>] [--preset-dir <dir>] [--profile <name>] [--update]
  rdt bundle validate <file> [--preset-dir <dir>] [--profile <name>]`

func runBundleCommand(args []string) (commandResult, error) {
	if len(args) == 0 || (len(args) == 1 && (args[0] == "--help" || args[0] == "-h")) {
		return helpResult{bundleUsage}, nil
	}
	if args[0] == "export" {
		return runBundleExport(args[1:])
	}
	if args[0] == "verify" {
		return runBundleVerify(args[1:])
	}
	if args[0] == "plan" {
		return runBundlePlan(args[1:])
	}
	if args[0] == "apply" {
		return runBundleApply(args[1:])
	}
	if args[0] != "validate" {
		return nil, invalidArguments("expected bundle validate, export, verify, plan or apply. " + bundleUsage)
	}
	args = args[1:]
	var path string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		path, args = args[0], args[1:]
	}

	flags := flag.NewFlagSet("bundle validate", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	presetDir := flags.String("preset-dir", "", "local preset catalog")
	profile := bundleProfileFlag(flags)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{bundleUsage}, nil
		}
		return nil, invalidArguments("invalid bundle validate flags. " + bundleUsage)
	}
	if path == "" || flags.NArg() != 0 {
		return nil, invalidArguments("bundle validate requires one file. " + bundleUsage)
	}

	requests, err := readBundle(path, *profile, *presetDir)
	if err != nil {
		return nil, err
	}
	requests, err = resolveCatalogRequests(*presetDir, requests)
	if err != nil {
		return nil, err
	}
	if err := add.ValidateBundle(*presetDir, requests); err != nil {
		return nil, err
	}
	return bundleValidationResult{Valid: true, PresetCount: len(requests)}, nil
}

type bundleValidationResult struct {
	Valid       bool `json:"valid"`
	PresetCount int  `json:"preset_count"`
}

func (r bundleValidationResult) writeText(out io.Writer) error {
	_, err := fmt.Fprintln(out, "Bundle is valid.")
	return err
}

func runBundle(args []string, jsonMode bool) (commandResult, error) {
	flags := flag.NewFlagSet("add --bundle", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var path string
	flags.Func("bundle", "read a YAML bundle", func(value string) error {
		if path != "" || value == "" {
			return errors.New("expected one bundle path")
		}
		path = value
		return nil
	})
	presetDir := flags.String("preset-dir", "", "local preset catalog")
	profile := bundleProfileFlag(flags)
	paths := add.ComposeFiles{Output: defaultComposePath}
	flags.StringVar(&paths.Output, "f", paths.Output, "path to the Compose output file")
	flags.StringVar(&paths.Base, "base", "", "existing Compose file to check before writing an override")
	autoPort := flags.Bool("auto-port", false, "choose available replacements for conflicting default host ports")
	flags.BoolVar(&paths.NoHistory, "no-history", false, "skip the local history journal and undo")
	dryRun := flags.Bool("dry-run", false, "show the proposed diff")
	showLaunchCommand := flags.Bool("show-launch-command", false, "print Docker Compose startup commands after applying")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{usage}, nil
		}
		return nil, invalidArguments("invalid bundle flags. Use one --bundle <file> and supported options. Run rdt add --help for details.")
	}
	if path == "" {
		return nil, invalidArguments("provide --bundle <file> or put the preset name immediately after add")
	}
	if flags.NArg() != 0 {
		return nil, invalidArguments("--bundle cannot be combined with preset names or extra arguments")
	}
	if err := validateComposeFlags(flags, &paths); err != nil {
		return nil, err
	}

	requests, err := readBundle(path, *profile, *presetDir)
	if err != nil {
		return nil, err
	}
	requests, err = resolveCatalogRequests(*presetDir, requests)
	if err != nil {
		return nil, err
	}
	for i := range requests {
		requests[i].AutoPort = *autoPort
	}
	change, err := add.RunBundle(paths, *presetDir, requests, *dryRun)
	if err != nil || jsonMode || change.Status != add.Applied {
		return mutationResult(change, err)
	}
	names := make([]string, len(requests))
	for i, request := range requests {
		names[i] = request.ID
		if request.Name != "" {
			names[i] = request.Name + " (" + request.ID + ")"
		}
	}
	return appliedAdd(change, paths, names, *showLaunchCommand), nil
}

func bundleProfileFlag(flags *flag.FlagSet) *string {
	var profile string
	flags.Func("profile", "select a bundle profile", func(name string) error {
		if profile != "" || name == "" {
			return errors.New("expected one bundle profile name")
		}
		profile = name
		return nil
	})
	return &profile
}

func readBundle(path, profile, dir string) ([]add.PresetRequest, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, invalidArguments("open bundle: " + err.Error())
	}
	defer file.Close()
	requests, err := add.ParseCatalogBundle(file, profile, dir)
	if err != nil {
		return nil, invalidArguments(err.Error())
	}
	return requests, nil
}
