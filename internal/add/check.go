package add

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	ComposeUnavailable FailureKind = "compose_unavailable"
	ComposeInvalid     FailureKind = "invalid_compose"
	VariablesMissing   FailureKind = "missing_variables"
	ComposeCheckFailed FailureKind = "compose_check_failed"
)

type CheckResult struct {
	Valid            bool     `json:"valid"`
	MissingVariables []string `json:"missing_variables,omitempty"`
}

// Compose reports an unset substitution as a warning and a required substitution as an error.
const composeVariableName = `[A-Za-z_][A-Za-z0-9_]*`

var unsetComposeVariable = regexp.MustCompile(
	`(?m)^(?:time="[^"\r\n]*" level=warning msg="|WARN(?:ING)?(?:\[[0-9]+\])?[ \t]+)?The \\?"(` +
		composeVariableName + `)\\?" variable is not set\. Defaulting to a blank string\."?\r?$`)
var requiredComposeVariable = regexp.MustCompile(
	`(?m)^(?:error while interpolating|failed to read) [^\r\n]*?: required variable (` +
		composeVariableName + `) is missing a value(?::|[ \t]*\r?$)`)
var invalidDependsOn = regexp.MustCompile(
	`(?m)^validating [^\r\n]+: services\.[A-Za-z0-9._-]+\.depends_on must be a array\r?$`)
var undefinedComposeDependency = regexp.MustCompile(
	`(?m)^service "[A-Za-z0-9._-]+" depends on undefined service "(?:[^"\\\r\n]|\\[^\r\n])*": invalid compose project\r?$`)

// CheckCompose validates the effective Compose model without printing it.
func CheckCompose(ctx context.Context, files []string, envFile string) (CheckResult, error) {
	if len(files) == 0 || slices.Contains(files, "") {
		return checkFailure(InputFailure, "compose check requires one or more non-empty -f paths")
	}
	for i, path := range files {
		if !isRegularFile(path) {
			return checkFailure(ComposeInvalid, fmt.Sprintf("Compose file %d must be a readable local regular file", i+1))
		}
	}
	if envFile != "" && !isRegularFile(envFile) {
		return checkFailure(ComposeInvalid, "the environment file must be a readable local regular file")
	}

	docker, err := exec.LookPath("docker")
	if err != nil {
		return checkFailure(ComposeUnavailable, "Docker Compose CLI is unavailable")
	}
	if err := composeCommand(ctx, docker, "version", "--short").Run(); err != nil {
		if ctx.Err() != nil {
			return checkFailure(ComposeCheckFailed, "Docker Compose did not respond before the check ended")
		}
		return checkFailure(ComposeUnavailable, "Docker Compose CLI is unavailable")
	}

	var args []string
	for _, path := range files {
		args = append(args, "--file="+path)
	}
	if envFile != "" {
		args = append(args, "--env-file="+envFile)
	}

	var stderr bytes.Buffer
	cmd := composeCommand(ctx, docker, append(args, "config", "--quiet")...)
	cmd.Stderr = &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		return checkFailure(ComposeCheckFailed, "Docker Compose did not finish before the check ended")
	}
	if names := missingComposeVariables(stderr.Bytes()); len(names) != 0 {
		return CheckResult{MissingVariables: names}, &Failure{
			Kind: VariablesMissing,
			Err:  fmt.Errorf("missing Compose variables: %s", strings.Join(names, ", ")),
		}
	}

	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return CheckResult{Valid: true}, nil
	case errors.As(err, &exitErr) && exitErr.ExitCode() > 0:
		return checkFailure(ComposeInvalid, invalidComposeMessage(stderr.Bytes()))
	default:
		return checkFailure(ComposeCheckFailed, "could not run Docker Compose config")
	}
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func composeCommand(ctx context.Context, docker string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, docker, append([]string{"compose", "--ansi", "never"}, args...)...)
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func missingComposeVariables(stderr []byte) []string {
	names := make(map[string]struct{})
	for line := range bytes.Lines(stderr) {
		if match := requiredComposeVariable.FindSubmatch(line); match != nil {
			names[string(match[1])] = struct{}{}
			// A required-variable error can end in a multiline user message.
			break
		}
		if match := unsetComposeVariable.FindSubmatch(line); match != nil {
			names[string(match[1])] = struct{}{}
		}
	}
	return slices.Sorted(maps.Keys(names))
}

func invalidComposeMessage(stderr []byte) string {
	// Paths and identifiers in Compose diagnostics can contain private values.
	switch {
	case invalidDependsOn.Match(stderr):
		return "services.<service>.depends_on must be a list or mapping"
	case undefinedComposeDependency.Match(stderr):
		return "services.<service>.depends_on references an undefined service"
	default:
		return "Docker Compose rejected the project configuration"
	}
}

func checkFailure(kind FailureKind, message string) (CheckResult, error) {
	return CheckResult{}, &Failure{Kind: kind, Err: errors.New(message)}
}
