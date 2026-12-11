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
		{"compose subcommand", "1", []string{"cl", "compose"}, []string{"cleanup-preview"}},
		{"json command", "1", []string{"pre", "--json"}, []string{"preset"}},
		{"context flag", "2", []string{"--mem", "add", "redis"}, []string{"--memory"}},
		{"other context flag", "2", []string{"--mem", "preset", "list"}, nil},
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
