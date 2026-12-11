package diagnostics

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"rdt/internal/projecterror"
)

func TestMissingComposeVariables(t *testing.T) {
	stderr := `time="2026-12-07T01:55:15+03:00" level=warning msg="The \"ZED\" variable is not set. Defaulting to a blank string."
time="2026-12-07T01:55:15+03:00" level=warning msg="The \"ZED\" variable is not set. Defaulting to a blank string."
WARN[0000] The "ALPHA" variable is not set. Defaulting to a blank string.
invalid field: The "NOT_A_DIAGNOSTIC" variable is not set. Defaulting to a blank string.
error while interpolating services.app.image: required variable TOKEN is missing a value: secret default hint
The "USER_MESSAGE" variable is not set. Defaulting to a blank string.
`
	want := []string{"ALPHA", "TOKEN", "ZED"}
	if names := missingComposeVariables([]byte(stderr)); !slices.Equal(names, want) {
		t.Errorf("missing variables = %v, want %v", names, want)
	}
}

func TestCheckCompose(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Docker fixture uses /bin/sh")
	}

	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir)
	for _, name := range []string{"base.yaml", "override.yaml", "project.env"} {
		writeFixture(t, name, "")
	}

	docker := filepath.Join(dir, "docker")
	script := `#!/bin/sh
if [ "$*" = "compose --ansi never version --short" ]; then
    [ "$RDT_TEST_COMPOSE_OUTCOME" != "unavailable" ]
    exit
fi
if [ "$*" != "compose --ansi never --file=base.yaml --file=override.yaml --env-file=project.env config --quiet" ]; then
    exit 15
fi
case "$RDT_TEST_COMPOSE_OUTCOME" in
    valid)
        printf 'resolved model with secret\n'
        ;;
    warning)
        printf 'The "UNSET" variable is not set. Defaulting to a blank string.\n' >&2
        ;;
    required)
        printf 'failed to read project.env: required variable TOKEN is missing a value: synthetic secret\n' >&2
        exit 1
        ;;
    invalid_depends_on)
        printf 'validating /private/synthetic-secret-path/compose.yaml: services.synthetic-secret-service.depends_on must be a array\n' >&2
        exit 1
        ;;
    undefined_dependency)
        printf '%s\n' 'service "synthetic-secret-service" depends on undefined service "synthetic secret \"dependency\"": invalid compose project' >&2
        exit 1
        ;;
    empty_dependency)
        printf 'service "synthetic-secret-service" depends on undefined service "": invalid compose project\n' >&2
        exit 1
        ;;
    invalid)
        printf 'validating compose.yaml: services.web.depends_on must be a array: synthetic secret\n' >&2
        printf 'synthetic secret: service "web" depends on undefined service "db": invalid compose project\n' >&2
        printf 'service "web" depends on undefined service "a "malformed" diagnostic": invalid compose project\n' >&2
        exit 1
        ;;
esac
`
	if err := os.WriteFile(docker, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	files := []string{"base.yaml", "override.yaml"}
	for _, test := range []struct {
		outcome string
		code    projecterror.Kind
		missing []string
		message string
	}{
		{outcome: "valid"},
		{outcome: "warning", code: VariablesMissing, missing: []string{"UNSET"}, message: "missing Compose variables: UNSET"},
		{outcome: "required", code: VariablesMissing, missing: []string{"TOKEN"}, message: "missing Compose variables: TOKEN"},
		{outcome: "invalid_depends_on", code: projecterror.InvalidCompose, message: "services.<service>.depends_on must be a list or mapping"},
		{outcome: "undefined_dependency", code: projecterror.InvalidCompose, message: "services.<service>.depends_on references an undefined service"},
		{outcome: "empty_dependency", code: projecterror.InvalidCompose, message: "services.<service>.depends_on references an undefined service"},
		{outcome: "invalid", code: projecterror.InvalidCompose, message: "Docker Compose rejected the project configuration"},
		{outcome: "unavailable", code: ComposeUnavailable, message: "Docker Compose CLI is unavailable"},
	} {
		t.Run(test.outcome, func(t *testing.T) {
			t.Setenv("RDT_TEST_COMPOSE_OUTCOME", test.outcome)
			result, err := CheckCompose(t.Context(), files, "project.env")
			if result.Valid != (test.code == "") || !slices.Equal(result.MissingVariables, test.missing) {
				t.Fatalf("unexpected result %+v, %v", result, err)
			}
			if test.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}

			var failure *projecterror.Error
			if !errors.As(err, &failure) || failure.Kind != test.code || err.Error() != test.message {
				t.Errorf("expected %q error with message %q, got %v", test.code, test.message, err)
			}
		})
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := CheckCompose(ctx, files, "project.env")
	var failure *projecterror.Error
	if !errors.As(err, &failure) || failure.Kind != ComposeCheckFailed {
		t.Fatalf("expected check failure on cancellation, got %v", err)
	}
}
