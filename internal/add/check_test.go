package add

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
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
    invalid)
        printf 'invalid resolved value: synthetic secret\n' >&2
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
		code    FailureKind
		missing []string
	}{
		{outcome: "valid"},
		{outcome: "warning", code: VariablesMissing, missing: []string{"UNSET"}},
		{outcome: "required", code: VariablesMissing, missing: []string{"TOKEN"}},
		{outcome: "invalid", code: ComposeInvalid},
		{outcome: "unavailable", code: ComposeUnavailable},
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

			var failure *Failure
			if !errors.As(err, &failure) || failure.Kind != test.code || strings.Contains(err.Error(), "synthetic secret") {
				t.Errorf("expected safe %q error, got %v", test.code, err)
			}
		})
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := CheckCompose(ctx, files, "project.env")
	var failure *Failure
	if !errors.As(err, &failure) || failure.Kind != ComposeCheckFailed {
		t.Fatalf("expected check failure on cancellation, got %v", err)
	}
}
