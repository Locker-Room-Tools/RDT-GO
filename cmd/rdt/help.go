package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"golang.org/x/term"
)

func topLevelHelp(out io.Writer) helpResult {
	file, ok := out.(*os.File)
	if !ok || !isTerminal(file) || (runtime.GOOS == "windows" && os.Getenv("WT_SESSION") == "" && os.Getenv("TERM") == "") {
		return helpResult{usage}
	}
	width, _, err := term.GetSize(int(file.Fd()))
	if err != nil {
		return helpResult{usage}
	}
	return helpResult{terminalHelp(width)}
}

func terminalHelp(width int) string {
	if width < 80 || os.Getenv("TERM") == "dumb" || os.Getenv("NO_COLOR") != "" {
		return usage
	}
	accent := "\x1b[35m"
	switch os.Getenv("COLORFGBG") {
	case "15;0", "7;0":
		accent = "\x1b[38;2;210;164;255m"
	case "0;15", "0;7":
		accent = "\x1b[38;2;104;36;196m"
	}
	return fmt.Sprintf(`%[1]s  █████▀▀█%[2]s   RDT Go   /  LRT
%[1]s▄▄▄▄▄▄▄▄%[2]s     Build and preview Docker Compose projects.
%[1]s▀▀▀▀▀  ▀%[2]s
%[1]s█▀▀█▀▀█▀▀█%[2]s   rdt [command] [options]

%[3]s

Example:
  rdt add redis --dry-run`, accent, "\x1b[0m", usage)
}

// Scope help only after the command parser has recognized a help request.
// A value such as "-f --help" must still be treated as a path.
func commandHelp(args []string, original helpResult) helpResult {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return original
	}
	command := args[0]
	switch command {
	case "bundle", "catalog", "compose", "preset", "history":
		if len(args) > 1 && !strings.HasPrefix(args[1], "-") {
			command += " " + args[1]
		}
	}

	text := original.Usage
	if text == usage || text == bundleUsage || text == catalogUsage {
		var lines []string
		prefix := "  rdt " + command
		selected := false
		for line := range strings.SplitSeq(usage, "\n") {
			if !strings.HasPrefix(line, "    ") {
				selected = line == prefix || strings.HasPrefix(line, prefix+" ")
			}
			if selected {
				lines = append(lines, line)
			}
		}
		if len(lines) == 0 {
			return original
		}
		text = "Usage:\n" + strings.Join(lines, "\n")
	}
	if examples := commandExamples[command]; examples != "" {
		text += "\n\nExamples\n  " + strings.ReplaceAll(examples, "\n", "\n  ")
	}
	return helpResult{text}
}

var commandExamples = map[string]string{
	"add": `rdt add redis --dry-run
rdt add redis --set publish=true --set port=6380
rdt add postgres redis --dry-run
rdt add --bundle stack.yaml --profile local --dry-run`,
	"wizard":                  "rdt wizard redis",
	"preset":                  "rdt preset list --details\nrdt preset show redis",
	"preset list":             "rdt preset list --details\nrdt preset list --preset-dir ./presets",
	"preset show":             "rdt preset show redis",
	"preset validate":         "rdt preset validate redis --set publish=true --set port=6380",
	"preset init":             "rdt preset init site --type provider --preset-dir ./presets",
	"preset test":             "rdt preset test redis\nrdt preset test probe --preset-dir ./presets --bundle stack.yaml",
	"catalog":                 "rdt catalog validate ./presets",
	"catalog validate":        "rdt catalog validate ./presets",
	"catalog add":             "rdt catalog add team ./presets",
	"catalog remove":          "rdt catalog remove team",
	"catalog list":            "rdt --json catalog list",
	"bundle":                  "rdt bundle validate stack.yaml\nrdt bundle plan stack.yaml --diff",
	"bundle validate":         "rdt bundle validate stack.yaml --profile local",
	"bundle plan":             "rdt bundle plan stack.yaml --diff",
	"bundle verify":           "rdt bundle verify stack.yaml",
	"bundle apply":            "rdt bundle apply stack.yaml --profile local",
	"bundle export":           "rdt bundle export -f compose.yaml > stack.yaml",
	"compose":                 "rdt compose lint -f compose.yaml\nrdt compose check -f compose.yaml",
	"compose env":             "rdt compose env -f compose.yaml --write-example",
	"compose check":           "rdt compose check -f compose.yaml -f compose.override.yaml",
	"compose lint":            "rdt compose lint -f compose.yaml --format sarif",
	"compose override":        "rdt compose override redis --base compose.yaml -f compose.override.yaml --clear-ports --dry-run",
	"compose graph":           "rdt compose graph -f compose.yaml --format mermaid",
	"compose diagnose":        "rdt compose diagnose -f compose.yaml",
	"compose status":          "rdt compose status -f compose.yaml",
	"compose cleanup-preview": "rdt compose cleanup-preview -f compose.yaml",
	"compose image-updates":   "rdt compose image-updates -f compose.yaml",
	"compose image-digests":   "rdt compose image-digests -f compose.yaml --service redis --resolve",
	"remove":                  "rdt remove redis --dry-run",
	"history":                 "rdt history -f compose.yaml",
	"history show":            "rdt history show 1 -f compose.yaml",
	"undo":                    "rdt undo --dry-run",
	"doctor":                  "rdt doctor -f compose.yaml",
	"update":                  "rdt update --check",
}
