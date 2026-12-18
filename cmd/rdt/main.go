package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	"rdt/internal/add"
	"rdt/internal/preset"
	"rdt/internal/teamcatalog"
	"rdt/internal/version"
)

const usage = `Usage:

Generate a Compose project
  rdt
  rdt add <preset> [--preset-dir <dir>] [-f <compose-file>] [--base <base-file>] [--network <name>] [--data-volume <key> | --data-bind <path>] [--container-name <name>] [--cpus <cores>] [--memory <size>] [[--set key=value]... | --params-stdin] [--auto-port] [--no-history] [--dry-run] [--show-launch-command]
                   [--healthcheck-interval <duration>] [--healthcheck-timeout <duration>] [--healthcheck-start-period <duration>] [--healthcheck-start-interval <duration>] [--healthcheck-retries <count>]
                   [--depends-on <service>[=<condition>]]...
  rdt add <preset> <preset>... [--preset-dir <dir>] [-f <compose-file>] [--base <base-file>] [--auto-port] [--no-history] [--dry-run] [--show-launch-command]
  rdt add --bundle <file> [--preset-dir <dir>] [--profile <name>] [-f <compose-file>] [--base <base-file>] [--auto-port] [--no-history] [--dry-run] [--show-launch-command]
  rdt add <preset> [-f <compose-file>] [--base <base-file>] --list-networks
  rdt wizard <preset> [--preset-dir <dir>] [-f <compose-file>] [--base <base-file>]

Work with bundles
  rdt bundle export -f <compose-file>
  rdt bundle verify <file> [-f <compose-file>] [--preset-dir <dir>] [--profile <name>]
  rdt bundle plan <file> [-f <compose-file>] [--preset-dir <dir>] [--profile <name>] [--check] [--diff]
  rdt bundle apply <file> [-f <compose-file>] [--preset-dir <dir>] [--profile <name>] [--update]
  rdt bundle validate <file> [--preset-dir <dir>] [--profile <name>]

Explore and author presets
  rdt preset list [--details] [--preset-dir <dir>]
  rdt preset show <preset> [--preset-dir <dir>]
  rdt preset validate <preset> [[--set key=value]... | --params-stdin] [--preset-dir <dir>]
  rdt preset test <id> [--preset-dir <dir>] [--bundle <file>]
  rdt preset init <id> --preset-dir <dir> [--type standalone|provider|consumer] [--provider <id>]
  rdt catalog validate <dir>
  rdt catalog add <name> <dir>
  rdt catalog add-remote <name> --url <https-base> --revision <commit-id> --sha256 <digest>
  rdt catalog update <name> [--revision <commit-id> --sha256 <digest>]
  rdt catalog remove <name>
  rdt catalog list

Inspect and edit Compose files
  rdt compose lint -f <compose-file> [-f <override-file>]... [--format <text|sarif>]
  rdt compose check -f <compose-file> [-f <override-file>]... [--env-file <file>]
  rdt compose diagnose -f <compose-file> [-f <override-file>]... [--env-file <file>]
  rdt compose cleanup-preview -f <compose-file> [-f <override-file>]...
  rdt compose env -f <compose-file> [-f <override-file>]... [--write-example | --generate <variable> ...]
  rdt compose status -f <compose-file> [-f <override-file>]... [--project-name <name>]
  rdt compose graph -f <compose-file> [-f <override-file>] [--format <text|mermaid>]
  rdt compose image-updates -f <compose-file>
  rdt compose image-digests -f <compose-file> [--service <name>] [--resolve]
                   or -f <compose-file> --service <name> --expect-image <ref> [--expect-platform <platform>] --apply <digest>
  rdt compose override <service> --base <base-file> -f <override-file> [--image <ref>] [--clear-ports] [--replace] [--dry-run]
  rdt remove <service> [-f <compose-file>] [--base <base-file>] [--dry-run]

Review local changes
  rdt history [-f <compose-file>]
  rdt history show <id> [-f <compose-file>]
  rdt undo [-f <compose-file>] [--dry-run]

Tools and global options
  rdt doctor [-f <compose-file>]
  rdt uninstall <rdt|rdt-mcp|rdt-grpc|all> [--bin-dir <dir>]
  rdt update [--check | --yes]
  rdt completion <bash|zsh|fish|powershell>
  rdt --version
  rdt --json <command> ...`

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		var reported *reportedError
		if errors.As(err, &reported) {
			os.Exit(reported.exitCode)
		}
		fmt.Fprintln(os.Stderr, "rdt:", err)
		os.Exit(1)
	}
}

func run(args []string, input io.Reader, out io.Writer) error {
	if len(args) == 0 {
		if isTerminal(input) && isTerminal(out) {
			return (&serviceTUI{}).run(out)
		}
		return helpResult{usage}.writeText(out)
	}

	jsonMode := len(args) > 0 && args[0] == "--json"
	if jsonMode {
		args = args[1:]
	}
	if len(args) > 0 && (args[0] == "completion" || args[0] == "__complete") {
		if jsonMode {
			return writeJSONResponse(out, nil, invalidArguments("completion uses shell output"))
		}
		return runCompletion(args[0], args[1:], input, out)
	}

	if len(args) > 0 && args[0] == "wizard" {
		if jsonMode {
			return writeJSONResponse(out, nil, invalidArguments("wizard uses interactive text output"))
		}
		return explainError(runWizard(args[1:], input, out))
	}

	result, err := execute(args, input, out, jsonMode)
	if jsonMode {
		return writeJSONResponse(out, result, err)
	}
	if err != nil {
		switch result.(type) {
		case composeDiagnostics, composeLintResult, doctorResult, bundlePlanResult:
			return errors.Join(err, result.writeText(out))
		}
		return explainError(err)
	}
	if help, ok := result.(helpResult); ok {
		if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
			return topLevelHelp(out).writeText(out)
		}
		return commandHelp(args, help).writeText(out)
	}
	return result.writeText(out)
}

func execute(args []string, input io.Reader, out io.Writer, jsonMode bool) (commandResult, error) {
	if len(args) == 1 && args[0] == "--version" {
		return versionResult{Version: version.Value}, nil
	}

	if len(args) > 0 && args[0] == "bundle" {
		return runBundleCommand(args[1:])
	}
	if len(args) > 0 && args[0] == "catalog" {
		return runCatalog(args[1:])
	}

	if len(args) > 0 && args[0] == "compose" {
		return runCompose(args[1:], jsonMode)
	}

	if len(args) > 0 && args[0] == "remove" {
		return runRemove(args[1:])
	}

	if len(args) > 0 && args[0] == "history" {
		return runHistory(args[1:])
	}
	if len(args) > 0 && args[0] == "undo" {
		return runUndo(args[1:])
	}
	if len(args) > 0 && args[0] == "doctor" {
		return runDoctor(args[1:])
	}

	if len(args) > 0 && args[0] == "uninstall" {
		return runUninstall(args[1:])
	}

	if len(args) > 0 && args[0] == "update" {
		return runUpdate(args[1:], input, out, jsonMode)
	}

	if len(args) > 1 && args[0] == "preset" {
		switch args[1] {
		case "list", "show":
			return runPresetDiscovery(args[1:])
		case "test":
			return runPresetTest(args[2:])
		case "init":
			return runPresetInit(args[2:])
		}
	}

	// Preset and batch forms start with a preset ID. Let the bundle flag set
	// consume its own values so a path that looks like a flag stays a path.
	if len(args) > 1 && args[0] == "add" && strings.HasPrefix(args[1], "-") {
		return runBundle(args[1:], jsonMode)
	}

	command := "add"
	if len(args) > 0 && args[0] == "preset" {
		command = "validate"
		args = args[1:]
	}

	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return helpResult{usage}, nil
	}
	if len(args) < 2 || args[0] != command {
		return nil, invalidArguments("expected a command and preset. " + usage)
	}
	if args[1] == "--help" || args[1] == "-h" {
		return helpResult{usage}, nil
	}

	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	// flag diagnostics include raw arguments, which can contain secrets.
	flags.SetOutput(io.Discard)
	presetDir := flags.String("preset-dir", "", "local preset catalog")
	paths := add.ComposeFiles{Output: defaultComposePath}
	var options add.Options
	var argumentErr error
	var dryRun, listNetworks, showLaunchCommand bool
	if command == "add" {
		flags.StringVar(&paths.Output, "f", paths.Output, "path to the Compose output file")
		flags.StringVar(&paths.Base, "base", "", "existing Compose file to check before writing an override")
		flags.StringVar(&options.Network, "network", "", "attach to a declared Compose network by key")
		flags.Func("container-name", "set an explicit Compose container name", func(name string) error {
			options.ContainerName = &name
			return nil
		})
		flags.Func("cpus", "limit the number of CPU cores", func(cores string) error {
			options.CPUs = &cores
			return nil
		})
		flags.Func("memory", "limit memory using a Compose byte value", func(size string) error {
			options.Memory = &size
			return nil
		})
		for _, timing := range []struct {
			name        string
			description string
			target      **string
		}{
			{"interval", "time between health probes", &options.Healthcheck.Interval},
			{"timeout", "time allowed for a health probe", &options.Healthcheck.Timeout},
			{"start-period", "initial grace period for health probes", &options.Healthcheck.StartPeriod},
			{"start-interval", "time between health probes during the grace period", &options.Healthcheck.StartInterval},
			{"retries", "number of failed probes before marking the container unhealthy", &options.Healthcheck.Retries},
		} {
			flags.Func("healthcheck-"+timing.name, timing.description, func(value string) error {
				*timing.target = &value
				return nil
			})
		}
		flags.Func("depends-on", "wait for service_started (default) or service_healthy", func(value string) error {
			service, condition, explicit := strings.Cut(value, "=")
			if !explicit {
				condition = "service_started"
			}
			options.Dependencies = append(options.Dependencies, add.StartupDependency{
				Service: service, Condition: condition,
			})
			return nil
		})
		setMount := func(kind add.MountKind) func(string) error {
			return func(source string) error {
				if options.Mount.Kind != "" && options.Mount.Kind != kind {
					argumentErr = invalidArguments("--data-volume and --data-bind cannot be combined")
					return argumentErr
				}
				options.Mount = add.DataMount{Kind: kind, Source: source}
				return nil
			}
		}
		flags.Func("data-volume", "use a named Compose data volume by key", setMount(add.VolumeMount))
		flags.Func("data-bind", "bind a host path to the preset data directory", setMount(add.BindMount))
		flags.BoolVar(&listNetworks, "list-networks", false, "list the declared Compose network keys")
		flags.BoolVar(&paths.NoHistory, "no-history", false, "skip the local history journal and undo")
		flags.BoolVar(&dryRun, "dry-run", false, "show the proposed diff")
		flags.BoolVar(&options.AutoPort, "auto-port", false, "choose available replacements for conflicting default host ports")
		flags.BoolVar(&showLaunchCommand, "show-launch-command", false, "print Docker Compose startup commands after applying")
	}

	paramsStdin := flags.Bool("params-stdin", false, "read one JSON object from stdin")
	overrides := make(map[string]any)
	flags.Func("set", "override a parameter with key=value", func(input string) error {
		key, value, ok := strings.Cut(input, "=")
		if !ok || key == "" {
			argumentErr = invalidArguments("--set expects key=value")
			return argumentErr
		}
		overrides[key] = preset.TextValue(value)
		return nil
	})

	flagStart := 2
	if command == "add" {
		for flagStart < len(args) && !strings.HasPrefix(args[flagStart], "-") {
			flagStart++
		}
	}
	if err := flags.Parse(args[flagStart:]); err != nil {
		if argumentErr != nil {
			return nil, argumentErr
		}
		if errors.Is(err, flag.ErrHelp) {
			return helpResult{usage}, nil
		}
		return nil, invalidArguments("invalid " + command + " flags. " + usage)
	}
	if flags.NArg() != 0 {
		return nil, invalidArguments("unexpected positional arguments. " + usage)
	}
	batch := flagStart > 2
	if batch {
		var unsupported string
		flags.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "preset-dir", "f", "base", "auto-port", "no-history", "dry-run", "show-launch-command":
			default:
				if unsupported == "" {
					unsupported = f.Name
				}
			}
		})
		if unsupported != "" {
			return nil, invalidArguments("--" + unsupported + " requires a single preset")
		}
	}

	if listNetworks && showLaunchCommand {
		return nil, invalidArguments("--list-networks cannot be combined with --show-launch-command")
	}

	if *paramsStdin && len(overrides) != 0 {
		return nil, invalidArguments("--params-stdin cannot be combined with --set")
	}
	if command == "add" {
		if err := validateComposeFlags(flags, &paths); err != nil {
			return nil, err
		}
	}
	if listNetworks {
		if paths.NoHistory || !reflect.ValueOf(options).IsZero() || dryRun || *paramsStdin || len(overrides) != 0 {
			return nil, invalidArguments("--list-networks only reads the selected Compose files")
		}
		networks, err := add.DeclaredNetworks(paths)
		if err != nil {
			return nil, err
		}
		return networkListResult{Networks: networks}, nil
	}

	if *paramsStdin {
		params, err := readParams(input)
		if err != nil {
			return nil, err
		}
		overrides = params
	}

	var change add.ChangeResult
	var err error
	if batch {
		requests := make([]add.PresetRequest, 0, flagStart-1)
		for _, id := range args[1:flagStart] {
			requests = append(requests, add.PresetRequest{ID: id, AutoPort: options.AutoPort})
		}
		requests, err = resolveCatalogRequests(*presetDir, requests)
		if err != nil {
			return nil, err
		}
		change, err = add.RunBatch(paths, *presetDir, requests, dryRun)
	} else {
		id, dir, resolveErr := teamcatalog.Resolve(args[1], *presetDir)
		if resolveErr != nil {
			return nil, &add.Failure{Kind: add.PresetFailure, Err: resolveErr}
		}
		if command == "validate" {
			if err := add.ValidatePreset(id, dir, overrides); err != nil {
				return nil, err
			}
			return validationResult{Preset: args[1], Valid: true}, nil
		}
		change, err = add.Run(paths, id, dir, overrides, options, dryRun)
	}
	if err != nil || jsonMode || change.Status != add.Applied {
		return mutationResult(change, err)
	}
	return appliedAdd(change, paths, args[1:flagStart], showLaunchCommand), nil
}

const defaultComposePath = "compose.yaml"

var errBaseNeedsOverride = errors.New("enter an existing Compose base and an explicit override path")

func validateComposeFlags(flags *flag.FlagSet, paths *add.ComposeFiles) error {
	var baseSet, outputSet bool
	flags.Visit(func(f *flag.Flag) {
		baseSet = baseSet || f.Name == "base"
		outputSet = outputSet || f.Name == "f"
	})
	if err := validateComposePaths(*paths, baseSet, outputSet); err != nil {
		if err == errBaseNeedsOverride {
			return invalidArguments("--base requires an existing Compose path and an explicit -f override path")
		}
		return invalidArguments(err.Error() + ". " + usage)
	}
	if !outputSet {
		path, err := defaultTarget()
		if err != nil {
			return invalidArguments(err.Error())
		}
		paths.Output = path
	}
	return nil
}

func defaultTarget() (string, error) {
	var found []string
	for _, name := range []string{defaultComposePath, "compose.yml", "docker-compose.yaml", "docker-compose.yml"} {
		if _, err := os.Lstat(name); err == nil {
			found = append(found, name)
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	switch len(found) {
	case 0:
		return defaultComposePath, nil
	case 1:
		return found[0], nil
	default:
		return "", fmt.Errorf("multiple Compose files %q, select one explicitly with -f or Compose files", found)
	}
}

func validateComposePaths(paths add.ComposeFiles, baseSet, outputSet bool) error {
	if paths.Output == "" {
		return errors.New("empty Compose path")
	}
	if baseSet && (paths.Base == "" || !outputSet) {
		return errBaseNeedsOverride
	}
	return nil
}
