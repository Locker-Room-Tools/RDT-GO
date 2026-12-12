package add

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestPrepareEnvironment(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "compose.yaml")
	override := filepath.Join(dir, "compose.dev.yaml")
	example := filepath.Join(dir, ".env.example")
	env := filepath.Join(dir, ".env")
	writeFixture(t, base, `x-required: &required '${RDT_ENV_KEEP:?private message}'
services:
  app:
    image: 'alpine:${RDT_ENV_TAG:-latest}'
    environment:
      KEEP: *required
      NEW: $RDT_ENV_NEW
      NESTED: '${RDT_ENV_OUTER:-${RDT_ENV_FALLBACK:?private message}}'
      CONDITIONAL: '${RDT_ENV_ENABLED:+${RDT_ENV_CONDITIONAL:?private message}}'
      LITERAL: '$${RDT_ENV_ESCAPED}'
      HAS_DEFAULT: '${RDT_ENV_OPTIONAL:-}'
      '$RDT_ENV_KEY': literal
`)
	writeFixture(t, override, `services:
  app:
    environment:
      NEW: '${RDT_ENV_NEW:-made-up-default}'
      EMPTY: '${RDT_ENV_EMPTY?required}'
      EXPORTED: '${RDT_ENV_EXPORTED}'
`)
	t.Setenv("RDT_ENV_EXPORTED", "exported-credential")
	files := []string{base, override}
	want := []string{"RDT_ENV_EMPTY", "RDT_ENV_EXPORTED", "RDT_ENV_FALLBACK", "RDT_ENV_KEEP", "RDT_ENV_NEW"}
	result, err := PrepareEnvironment(files, EnvironmentOptions{})
	if err != nil || !slices.Equal(result.Required, want) || result.File != "" {
		t.Fatalf("unexpected environment listing: %+v, %v", result, err)
	}
	if _, err := os.Stat(example); !os.IsNotExist(err) {
		t.Fatalf("listing wrote an example file: %v", err)
	}

	const oldExample = "# preserve\r\nexport RDT_ENV_KEEP='original\r\nRDT_ENV_FAKE=multiline'\r\nRDT_ENV_FALLBACK: custom"
	writeFixture(t, example, oldExample)
	result, err = PrepareEnvironment(files, EnvironmentOptions{WriteExample: true})
	added := []string{"RDT_ENV_EMPTY", "RDT_ENV_EXPORTED", "RDT_ENV_NEW"}
	if err != nil || result.File != ".env.example" || !slices.Equal(result.Added, added) {
		t.Fatalf("unexpected example update: %+v, %v", result, err)
	}
	fullExample := oldExample + "\r\nRDT_ENV_EMPTY=\r\nRDT_ENV_EXPORTED=\r\nRDT_ENV_NEW=\r\n"
	if got := readFixture(t, example); got != fullExample {
		t.Fatalf("unexpected example file: %q", got)
	}
	if _, err := os.Stat(env); !os.IsNotExist(err) {
		t.Fatalf("writing an example also wrote .env: %v", err)
	}

	const oldEnv = "RDT_ENV_KEEP=existing-credential\nRDT_ENV_EMPTY=\n"
	writeFixture(t, env, oldEnv)
	options := EnvironmentOptions{Generate: []string{"RDT_ENV_NEW", "RDT_ENV_KEEP", "RDT_ENV_EMPTY", "RDT_ENV_NEW", "RDT_ENV_EXPORTED"}}
	result, err = PrepareEnvironment(files, options)
	skipped := []string{"RDT_ENV_EMPTY", "RDT_ENV_EXPORTED", "RDT_ENV_KEEP"}
	if err != nil || result.File != ".env" || !slices.Equal(result.Added, []string{"RDT_ENV_NEW"}) || !slices.Equal(result.Skipped, skipped) {
		t.Fatalf("unexpected credential update: %+v, %v", result, err)
	}
	envContents := readFixture(t, env)
	tail, hasPrefix := strings.CutPrefix(envContents, oldEnv+"RDT_ENV_NEW=")
	if !hasPrefix || !regexp.MustCompile(`^[A-Z2-7]{26,}\n$`).MatchString(tail) {
		t.Fatal("expected a random value appended after the existing environment entries")
	}
	if info, err := os.Stat(env); err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf(".env permissions must be private: %v, %v", info, err)
	}
	if got := readFixture(t, example); got != fullExample {
		t.Fatal("credential generation altered the example file")
	}
	result, err = PrepareEnvironment(files, options)
	if err != nil || len(result.Added) != 0 || readFixture(t, env) != envContents {
		t.Fatalf("repeated generation must preserve existing values: %+v, %v", result, err)
	}
}

func TestPrepareEnvironmentRejectsUnsafeUpdates(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "compose.yaml")
	env := filepath.Join(dir, ".env")
	example := filepath.Join(dir, ".env.example")
	const compose = "services: {app: {image: alpine, environment: ['TOKEN=${TOKEN:?required}']}}\n"
	writeFixture(t, base, compose)

	tests := []struct {
		name    string
		files   []string
		options EnvironmentOptions
		want    string
	}{
		{name: "missing flags", want: "requires one or more"},
		{name: "both write modes", files: []string{base}, options: EnvironmentOptions{WriteExample: true, Generate: []string{"TOKEN"}}, want: "single invocation"},
		{name: "missing input", files: []string{filepath.Join(dir, "missing.yaml")}, want: "readable regular file"},
		{name: "unknown variable", files: []string{base}, options: EnvironmentOptions{Generate: []string{"private-marker"}}, want: "expects a required variable name"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := PrepareEnvironment(test.files, test.options)
			if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "private-marker") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}

	writeFixture(t, example, compose)
	_, err := PrepareEnvironment([]string{example}, EnvironmentOptions{WriteExample: true})
	if err == nil || !strings.Contains(err.Error(), "also a selected Compose input") || readFixture(t, example) != compose {
		t.Fatalf("expected Compose input to be preserved: %v", err)
	}

	const malformed = "TOKEN='private-marker"
	writeFixture(t, env, malformed)
	_, err = PrepareEnvironment([]string{base}, EnvironmentOptions{Generate: []string{"TOKEN"}})
	if err == nil || !strings.Contains(err.Error(), "cannot parse .env") || strings.Contains(err.Error(), "private-marker") ||
		readFixture(t, env) != malformed {
		t.Fatalf("expected a redacted dotenv error: %v", err)
	}

	writeFixture(t, base, "services: {app: {image: '${TOKEN/unsupported/private-marker}'}}\n")
	_, err = PrepareEnvironment([]string{base}, EnvironmentOptions{})
	if err == nil || !strings.Contains(err.Error(), "invalid variable interpolation") || strings.Contains(err.Error(), "private-marker") {
		t.Fatalf("expected a redacted interpolation error: %v", err)
	}

	writeFixture(t, base, "services: [private-marker")
	_, err = PrepareEnvironment([]string{base}, EnvironmentOptions{})
	if err == nil || !strings.Contains(err.Error(), "YAML mapping") || strings.Contains(err.Error(), "private-marker") {
		t.Fatalf("expected a redacted YAML error: %v", err)
	}
}

func TestCollectAdjacentEnvironmentExpressions(t *testing.T) {
	required := make(map[string]bool)
	if err := collectInterpolation("mongodb://${USER:?required}:${PASS:?required}@db/${DB:-${FALLBACK}}/$${ESCAPED}:${OPT:-default}", required); err != nil {
		t.Fatal(err)
	}
	if len(required) != 3 || !required["USER"] || !required["PASS"] || !required["FALLBACK"] {
		t.Fatalf("unexpected variables %v", required)
	}
}
