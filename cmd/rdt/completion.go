package main

import (
	"embed"
	"fmt"
	"io"
	"strconv"
	"strings"

	"rdt/internal/preset"
	"rdt/internal/teamcatalog"
)

//go:embed completions/*
var completionScripts embed.FS

const completionShells = "bash zsh fish powershell"
const completionUsage = "Usage: rdt completion <bash|zsh|fish|powershell>"

func runCompletion(command string, args []string, input io.Reader, out io.Writer) error {
	if command == "completion" {
		if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
			return helpResult{completionUsage}.writeText(out)
		}
		if len(args) != 1 {
			return invalidArguments(completionUsage)
		}
		script, err := completionScripts.ReadFile("completions/" + args[0])
		if err != nil {
			return invalidArguments(completionUsage)
		}
		_, err = out.Write(script)
		return err
	}

	if len(args) != 1 {
		return invalidArguments("invalid completion request")
	}
	cursor, err := strconv.Atoi(args[0])
	if err != nil || cursor < 0 {
		return invalidArguments("invalid completion request")
	}
	// Read words from stdin so typed parameter values stay out of process arguments.
	request, err := io.ReadAll(input)
	if err != nil {
		return err
	}
	// PowerShell appends a newline when piping strings into a native command.
	words := strings.Split(strings.TrimRight(string(request), "\r\n"), "\x00")
	if len(words) < 2 || words[len(words)-1] != "" || cursor > len(words)-2 {
		return invalidArguments("invalid completion request")
	}
	prefix, words := words[0], words[1:len(words)-1]
	for _, candidate := range completionCandidates(words[:cursor], words[cursor:], prefix) {
		if strings.HasPrefix(candidate, prefix) {
			if _, err := fmt.Fprintln(out, candidate); err != nil {
				return err
			}
		}
	}
	return nil
}

type completionContext struct {
	positional string
	flags      string
}

// A trailing "=" marks a flag that consumes a value.
const batchCompletionFlags = "--preset-dir= -f= --base= --auto-port --no-history --dry-run --show-launch-command"

var completionContexts = map[string]completionContext{
	"add":                     {"<preset>", batchCompletionFlags + " --network= --data-volume= --data-bind= --container-name= --cpus= --memory= --set= --params-stdin --list-networks --healthcheck-interval= --healthcheck-timeout= --healthcheck-start-period= --healthcheck-start-interval= --healthcheck-retries= --depends-on="},
	"add batch":               {"", batchCompletionFlags},
	"add bundle":              {"", batchCompletionFlags + " --profile= --bundle="},
	"bundle apply":            {"<file>", "-f= --preset-dir= --profile= --update"},
	"bundle export":           {"", "-f="},
	"bundle plan":             {"<file>", "-f= --preset-dir= --profile= --check --diff"},
	"bundle verify":           {"<file>", "-f= --preset-dir= --profile="},
	"bundle validate":         {"<file>", "--preset-dir= --profile="},
	"catalog validate":        {"<file>", ""},
	"catalog add":             {},
	"catalog add-remote":      {"<id>", "--url= --revision= --sha256="},
	"catalog list":            {},
	"catalog remove":          {"<catalog>", ""},
	"catalog update":          {"<id>", "--revision= --sha256="},
	"wizard":                  {"<preset>", "--preset-dir= -f= --base="},
	"remove":                  {"<service>", "-f= --base= --dry-run"},
	"history":                 {"", "-f="},
	"history show":            {"<id>", "-f="},
	"undo":                    {"", "-f= --dry-run"},
	"doctor":                  {"", "-f="},
	"uninstall":               {"rdt rdt-mcp rdt-grpc all", "--bin-dir="},
	"preset list":             {"", "--details --preset-dir="},
	"preset show":             {"<preset>", "--preset-dir="},
	"preset validate":         {"<preset>", "--preset-dir= --set= --params-stdin"},
	"preset init":             {"<id>", "--preset-dir= --type= --provider="},
	"preset test":             {"<preset>", "--preset-dir= --bundle="},
	"compose check":           {"", "-f= --env-file="},
	"compose diagnose":        {"", "-f= --env-file="},
	"compose cleanup-preview": {"", "-f="},
	"compose env":             {"", "-f= --write-example --generate="},
	"compose lint":            {"", "-f= --format="},
	"compose status":          {"", "-f= --project-name="},
	"compose graph":           {"", "-f= --format="},
	"compose image-digests":   {"", "-f= --service= --resolve --expect-image= --expect-platform= --apply="},
	"compose override":        {"<service>", "--base= -f= --image= --clear-ports --replace --dry-run"},
	"update":                  {"", "--check --yes"},
	"completion":              {completionShells, ""},
}

func composeSubcommands(help string) []string {
	var commands []string
	for line := range strings.Lines(help) {
		synopsis, ok := strings.CutPrefix(line, "  rdt compose ")
		if ok {
			name, _, _ := strings.Cut(strings.TrimSpace(synopsis), " ")
			commands = append(commands, name)
		}
	}
	return commands
}

func completionContextFor(command, help string) (completionContext, bool) {
	context, ok := completionContexts[command]
	if !ok && strings.HasPrefix(command, "compose ") && strings.Contains(help, "\n  rdt "+command+" -f ") {
		return completionContext{flags: "-f="}, true
	}
	return context, ok
}

func completionCandidates(before, after []string, prefix string) []string {
	jsonMode := len(before) > 0 && before[0] == "--json"
	if jsonMode {
		before = before[1:]
	}
	if len(before) == 0 {
		commands := "add bundle remove history undo doctor uninstall catalog preset compose update --version --help -h"
		if !jsonMode {
			commands += " wizard completion --json"
		}
		return strings.Fields(commands)
	}

	command, args := before[0], before[1:]
	switch command {
	case "history":
		if len(args) == 0 {
			return strings.Fields("show -f --help -h")
		}
		if args[0] == "show" {
			command, args = "history show", args[1:]
		}
	case "add":
		if len(args) == 0 && strings.HasPrefix(prefix, "-") || len(args) > 0 && strings.HasPrefix(args[0], "-") {
			command = "add bundle"
		} else if len(args) > 0 {
			count := 0
			for count < len(args) && !strings.HasPrefix(args[count], "-") {
				count++
			}
			if count == len(args) && prefix != "" && !strings.HasPrefix(prefix, "-") {
				dir, _, _ := scanCompletionFlags(strings.Fields(batchCompletionFlags), after)
				ids, _ := teamcatalog.PresetIDs(dir)
				return ids
			}
			if count > 1 {
				command, args = "add batch", args[count:]
			}
		}
	case "bundle", "catalog", "preset", "compose":
		if len(args) == 0 {
			if command == "bundle" {
				return strings.Fields("apply export plan validate verify --help -h")
			}
			if command == "catalog" {
				return strings.Fields("add add-remote list remove update validate --help -h")
			}
			if command == "preset" {
				return strings.Fields("list show validate init test --help -h")
			}
			return append(composeSubcommands(usage), "--help", "-h")
		}
		command, args = command+" "+args[0], args[1:]
	case "wizard", "completion":
		if jsonMode {
			return nil
		}
	}
	context, ok := completionContextFor(command, usage)
	if !ok {
		return nil
	}
	if context.positional != "" {
		if len(args) == 0 {
			choices := []string{"--help", "-h"}
			switch context.positional {
			case "<preset>":
				if command == "add" {
					choices = append(choices, "--bundle")
				}
				if !strings.HasPrefix(prefix, "-") {
					dir, _, _ := scanCompletionFlags(strings.Fields(context.flags), after)
					list := teamcatalog.PresetIDs
					if command == "preset test" {
						list = preset.List
					}
					ids, _ := list(dir)
					choices = append(choices, ids...)
				}
			case "<catalog>":
				if !strings.HasPrefix(prefix, "-") {
					entries, _ := teamcatalog.List()
					for _, entry := range entries {
						choices = append(choices, entry.Name)
					}
				}
			case "<file>", "<service>", "<id>":
			default:
				choices = append(choices, strings.Fields(context.positional)...)
			}
			return choices
		}
		if strings.HasPrefix(args[0], "-") {
			return nil
		}
		args = args[1:]
	}

	if command == "completion" || command == "update" && len(args) != 0 {
		return nil
	}
	if command == "preset init" && len(args) > 0 && args[len(args)-1] == "--type" {
		return []string{"standalone", "provider", "consumer"}
	}
	options := strings.Fields(context.flags)
	_, hasBundle, ready := scanCompletionFlags(options, args)
	if !ready {
		return nil
	}
	candidates := []string{"--help", "-h"}
	for _, option := range options {
		if option == "--bundle=" && hasBundle {
			continue
		}
		if !jsonMode || option != "--details" {
			candidates = append(candidates, strings.TrimSuffix(option, "="))
		}
	}
	return candidates
}

func scanCompletionFlags(options, args []string) (presetDir string, hasBundle, ready bool) {
	for len(args) > 0 {
		name, value, inline := strings.Cut(args[0], "=")
		args = args[1:]
		if name == "--" || !strings.HasPrefix(name, "-") {
			return presetDir, hasBundle, false
		}
		name = strings.TrimLeft(name, "-")
		for _, option := range options {
			if strings.Trim(strings.TrimLeft(option, "-"), "=") != name || !strings.HasSuffix(option, "=") {
				continue
			}
			if !inline {
				if len(args) == 0 {
					return presetDir, hasBundle, false
				}
				value, args = args[0], args[1:]
			}
			switch name {
			case "preset-dir":
				presetDir = value
			case "bundle":
				if value == "" || hasBundle {
					return presetDir, hasBundle, false
				}
				hasBundle = true
			}
			break
		}
	}
	return presetDir, hasBundle, true
}
