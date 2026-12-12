package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCompletionScripts(t *testing.T) {
	for _, shell := range strings.Fields(completionShells) {
		t.Run(shell, func(t *testing.T) {
			var output bytes.Buffer
			err := run([]string{"completion", shell}, strings.NewReader(""), &output)
			if err != nil || !strings.Contains(output.String(), "__complete") {
				t.Fatalf("completion %s = %q, %v", shell, output.String(), err)
			}
		})
	}

	for _, args := range [][]string{
		{"completion"},
		{"completion", "unknown"},
		{"completion", "bash", "zsh"},
		{"__complete", "-1"},
		{"__complete", "0"},
	} {
		var output bytes.Buffer
		if err := run(args, strings.NewReader(""), &output); err == nil || output.Len() != 0 {
			t.Errorf("%v = %q, %v, want an error and empty output", args, output.String(), err)
		}
	}
}

func TestBashCompletionInlineValue(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("Bash is unavailable")
	}
	cmd := exec.Command(bash, "--noprofile", "--norc", "-c", `
		source completions/bash
		command() { printf '%s\n' --dry-run; }
		check() {
			COMP_LINE=$1
			COMP_POINT=${#COMP_LINE}
			COMP_CWORD=$2
			COMP_WORDS=(rdt add redis "${@:4}")
			_rdt_complete rdt "$3"
			printf '<%s>\n' "${COMPREPLY[@]}"
		}
		check 'rdt add redis --network=' 3 '' --network=
		check 'rdt add redis --network=' 5 '' --network =
		check 'rdt add redis --network=--d' 3 --d --network=--d
		check 'rdt add redis --network=host ' 4 '' --network=host ''
	`)
	output, err := cmd.CombinedOutput()
	if err != nil || string(output) != "<>\n<>\n<>\n<--dry-run>\n" {
		t.Fatalf("Bash completion output = %q, %v", output, err)
	}
}

func TestComposeCompletionFromUsage(t *testing.T) {
	const base = `Usage:
  rdt compose check -f <compose-file> [--env-file <file>]
  rdt add <preset> [-f <compose-file>]`
	if got := composeSubcommands(base); !slices.Equal(got, []string{"check"}) {
		t.Fatalf("base usage commands = %v, want [check]", got)
	}

	const extra = `
  rdt compose example -f <compose-file> [-f <override-file>]...
  rdt compose image-updates -f <compose-file>`
	if got := composeSubcommands(base + extra); !slices.Equal(got, []string{"check", "example", "image-updates"}) {
		t.Fatalf("extended usage commands = %v, want [check example image-updates]", got)
	}
	for _, command := range []string{"compose example", "compose image-updates"} {
		if _, ok := completionContextFor(command, base); ok {
			t.Errorf("%s unexpectedly found in base usage", command)
		}
		if got, ok := completionContextFor(command, base+extra); !ok || got.flags != "-f=" {
			t.Errorf("%s context = %v, %v, want -f= flag", command, got, ok)
		}
	}
	if got, ok := completionContextFor("compose check", base+extra); !ok || got.flags != "-f= --env-file=" {
		t.Errorf("compose check context = %v, %v, want -f= and --env-file= flags", got, ok)
	}
}

func TestCompletionCandidates(t *testing.T) {
	catalog := filepath.Join(t.TempDir(), "local catalog")
	for _, id := range []string{"redis-local", "redis;invalid"} {
		dir := filepath.Join(catalog, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "preset.yaml"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name   string
		cursor string
		words  []string
		want   []string
	}{
		{"command", "0", []string{"pre"}, []string{"preset"}},
		{"compose status subcommand", "1", []string{"sta", "compose"}, []string{"status"}},
		{"compose status project name", "2", []string{"--pro", "compose", "status"}, []string{"--project-name"}},
		{"compose graph subcommand", "1", []string{"gr", "compose"}, []string{"graph"}},
		{"compose lint format flag", "4", []string{"--fo", "compose", "lint", "-f", "compose.yaml"}, []string{"--format"}},
		{"compose graph format flag", "4", []string{"--fo", "compose", "graph", "-f", "compose.yaml"}, []string{"--format"}},
		{"compose subcommand", "1", []string{"cl", "compose"}, []string{"cleanup-preview"}},
		{"json command", "1", []string{"pre", "--json"}, []string{"preset"}},
		{"history command", "1", []string{"his", "--json"}, []string{"history"}},
		{"history flag", "1", []string{"-f", "history"}, []string{"-f"}},
		{"history subcommand", "1", []string{"sh", "history"}, []string{"show"}},
		{"history show flag", "4", []string{"-f", "--json", "history", "show", "1"}, []string{"-f"}},
		{"undo flag", "1", []string{"--dr", "undo"}, []string{"--dry-run"}},
		{"doctor command", "1", []string{"doc", "--json"}, []string{"doctor"}},
		{"doctor flag", "1", []string{"-f", "doctor"}, []string{"-f"}},
		{"context flag", "2", []string{"--mem", "add", "redis"}, []string{"--memory"}},
		{"no history", "2", []string{"--no", "add", "redis"}, []string{"--no-history"}},
		{"no batch history", "3", []string{"--no", "add", "redis", "postgres"}, []string{"--no-history"}},
		{"no bundle history", "3", []string{"--no", "add", "--bundle", "stack.yaml"}, []string{"--no-history"}},
		{"auto-port flag", "2", []string{"--au", "add", "redis"}, []string{"--auto-port"}},
		{"batch auto-port flag", "3", []string{"--au", "add", "redis", "postgres"}, []string{"--auto-port"}},
		{"bundle command", "0", []string{"bun"}, []string{"bundle"}},
		{"bundle subcommand", "1", []string{"val", "bundle"}, []string{"validate"}},
		{"bundle export", "1", []string{"exp", "bundle"}, []string{"export"}},
		{"bundle verify", "1", []string{"ver", "bundle"}, []string{"verify"}},
		{"bundle verify profile", "3", []string{"--pro", "bundle", "verify", "stack.yaml"}, []string{"--profile"}},
		{"bundle plan", "1", []string{"pl", "bundle"}, []string{"plan"}},
		{"bundle plan diff", "3", []string{"--di", "bundle", "plan", "stack.yaml"}, []string{"--diff"}},
		{"bundle plan check", "3", []string{"--ch", "bundle", "plan", "stack.yaml"}, []string{"--check"}},
		{"bundle apply", "1", []string{"ap", "bundle"}, []string{"apply"}},
		{"bundle apply update", "3", []string{"--up", "bundle", "apply", "stack.yaml"}, []string{"--update"}},
		{"bundle catalog flag", "3", []string{"--pre", "bundle", "validate", "stack.yaml"}, []string{"--preset-dir"}},
		{"bundle flag", "1", []string{"--bu", "add"}, []string{"--bundle"}},
		{"bundle history first", "1", []string{"--no", "add"}, []string{"--no-history"}},
		{"bundle profile first", "1", []string{"--pro", "add"}, []string{"--profile"}},
		{"bundle after boolean", "2", []string{"--bu", "add", "--no-history"}, []string{"--bundle"}},
		{"bundle after path", "3", []string{"--bu", "add", "-f", "--bundle"}, []string{"--bundle"}},
		{"profile before bundle", "3", []string{"--bu", "add", "--profile", "demo"}, []string{"--bundle"}},
		{"bundle already set", "3", []string{"--bu", "add", "--dry-run", "--bundle=stack.yaml"}, nil},
		{"reordered path value", "3", []string{"--dr", "add", "--no-history", "--bundle"}, nil},
		{"bundle file value", "2", []string{"--au", "add", "--bundle"}, nil},
		{"bundle add profile flag", "3", []string{"--pro", "add", "--bundle", "bundle.yaml"}, []string{"--profile"}},
		{"bundle validate profile flag", "3", []string{"--pro", "bundle", "validate", "bundle.yaml"}, []string{"--profile"}},
		{"batch has no profile flag", "3", []string{"--pro", "add", "redis", "postgres"}, nil},
		{"bundle auto-port flag", "3", []string{"--au", "add", "--bundle", "bundle.yaml"}, []string{"--auto-port"}},
		{"inline bundle flag", "2", []string{"--dr", "add", "--bundle=bundle.yaml"}, []string{"--dry-run"}},
		{"single preset flag excluded from bundle", "3", []string{"--mem", "add", "--bundle", "bundle.yaml"}, nil},
		{"other context flag", "2", []string{"--mem", "preset", "list"}, nil},
		{"catalog validate subcommand", "1", []string{"val", "catalog"}, []string{"validate"}},
		{"preset test subcommand", "1", []string{"te", "preset"}, []string{"test"}},
		{"preset test local ID", "2", []string{"red", "preset", "test", "--preset-dir=" + catalog}, []string{"redis-local"}},
		{"preset test bundle", "3", []string{"--bu", "preset", "test", "web"}, []string{"--bundle"}},
		{"preset init type", "4", []string{"con", "preset", "init", "probe", "--type"}, []string{"consumer"}},
		{"preset init provider", "3", []string{"--pro", "preset", "init", "probe"}, []string{"--provider"}},
		{"preset init subcommand", "1", []string{"ini", "preset"}, []string{"init"}},
		{"preset init flag", "3", []string{"--pre", "preset", "init", "my-web"}, []string{"--preset-dir"}},
		{"preset init ID is new", "2", []string{"red", "preset", "init", "--preset-dir=" + catalog}, nil},
		{"flag value", "3", []string{"--", "add", "redis", "--network"}, nil},
		{"builtin preset", "1", []string{"red", "add"}, []string{"redis"}},
		{"local preset", "1", []string{"red", "wizard", "--preset-dir", catalog}, []string{"redis-local"}},
		{"inline catalog", "2", []string{"red", "preset", "show", "--preset-dir=" + catalog}, []string{"redis-local"}},
		{"missing catalog", "2", []string{"red", "preset", "validate", "--preset-dir", catalog + "-missing"}, nil},
		{"completion shell", "1", []string{"pow", "completion"}, []string{"powershell"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			request := strings.Join(tc.words, "\x00") + "\x00"
			if err := run([]string{"__complete", tc.cursor}, strings.NewReader(request), &output); err != nil {
				t.Fatal(err)
			}
			if got := strings.Fields(output.String()); !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
