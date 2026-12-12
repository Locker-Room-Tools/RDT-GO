package add

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rdt/internal/history"
	"rdt/internal/preset"
)

func TestAddPreservesExistingCompose(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "docker-compose.yml")
	original := "# project note\nx-defaults: &base\n  restart: unless-stopped\nservices:\n  # existing web service\n  web:\n    <<: *base\n    image: ${WEB_IMAGE}\n    environment: [\"TOKEN=${TOKEN}\"]\n# volumes note\nvolumes:\n  keep: {}\n"
	writeFixture(t, path, original)

	if err := runWithDiff(ComposeFiles{Output: path}, "postgres", "", nil, false, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}

	output := readFixture(t, path)
	for _, kept := range []string{
		"# project note\nx-defaults: &base\n  restart: unless-stopped\n",
		"  # existing web service\n  web:\n    <<: *base\n    image: ${WEB_IMAGE}\n    environment: [\"TOKEN=${TOKEN}\"]\n",
		"# volumes note\nvolumes:\n",
		"  keep: {}\n",
		"${POSTGRES_PASSWORD:?set POSTGRES_PASSWORD}",
	} {
		if !strings.Contains(output, kept) {
			t.Errorf("missing original or rendered content %q\n%s", kept, output)
		}
	}

	if err := runWithDiff(ComposeFiles{Output: path}, "postgres", "", nil, false, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("want service collision, got %v", err)
	}
	if got := readFixture(t, path); got != output {
		t.Fatal("Compose changed after service conflict")
	}
}

func TestFlowComposeAndInheritedConflicts(t *testing.T) {
	t.Run("flow style", func(t *testing.T) {
		root := t.TempDir()
		path := filepath.Join(root, "compose.yaml")
		original := "{x-note: hé, services: &apps {app: {image: old, environment: [TOKEN=already-private]}}, volumes: {}} # root comment\n"
		writeFixture(t, path, original)

		var diff bytes.Buffer
		if err := runWithDiff(ComposeFiles{Output: path}, "postgres", "", nil, true, &diff); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(diff.String(), "already-private") || !strings.Contains(diff.String(), "postgres:") {
			t.Fatalf("invalid flow preview: %s", &diff)
		}
		if got := readFixture(t, path); got != original {
			t.Fatal("preview edited Compose")
		}

		if err := runWithDiff(ComposeFiles{Output: path}, "postgres", "", nil, false, &diff); err != nil {
			t.Fatal(err)
		}
		output := readFixture(t, path)
		if !strings.Contains(output, "x-note: hé, services: &apps {") ||
			!strings.Contains(output, "app: {image: old, environment: [TOKEN=already-private]}") ||
			!strings.Contains(output, "# root comment") {
			t.Fatalf("lost existing content: %s", output)
		}
	})

	t.Run("service inherited from an anchor", func(t *testing.T) {
		original := "x-apps: &apps\n  postgres: {image: keep}\nservices:\n  <<: *apps\n"
		path := filepath.Join(t.TempDir(), "compose.yaml")
		writeFixture(t, path, original)
		if err := runWithDiff(ComposeFiles{Output: path}, "postgres", "", nil, false, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Fatalf("want inherited service collision, got %v", err)
		}
		if got := readFixture(t, path); got != original {
			t.Fatal("Compose changed after inherited service conflict")
		}
	})

	t.Run("explicit section overrides a YAML merge", func(t *testing.T) {
		original := "x-defaults: &base {services: {postgres: {image: ignored}}}\n<<: *base\nservices: {}\n"
		path := filepath.Join(t.TempDir(), "compose.yaml")
		writeFixture(t, path, original)
		if err := runWithDiff(ComposeFiles{Output: path}, "postgres", "", nil, false, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		if got := readFixture(t, path); !strings.Contains(got, "services: {postgres: {image: \"postgres:16-alpine\"") {
			t.Fatalf("explicit section was not updated: %s", got)
		}
	})
}

func TestInvalidComposeFragment(t *testing.T) {
	for _, tc := range []struct {
		fragment string
		want     string
	}{
		{"services: {app: {image: one, image: two}}\n", "duplicate YAML key"},
		{"services: {app: image}\n", "needs a name and a mapping"},
		{"services: {first: {}, second: {}}\n", "exactly one Compose service"},
	} {
		if _, _, err := mergeCompose(nil, []byte(tc.fragment), nil, ""); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: expected error containing %q, got %v", tc.fragment, tc.want, err)
		}
	}
}

func TestNginxArtifactUsesCustomPath(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "compose.yaml")
	custom := filepath.Join(root, "custom", "nginx.conf")
	overrides := map[string]any{"config_dir": "./custom"}

	var diff bytes.Buffer
	if err := runWithDiff(ComposeFiles{Output: path}, "nginx-proxy", "", overrides, true, &diff); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--- /dev/null", "+++ b/compose.yaml", "+++ b/custom/nginx.conf", "source: \"./custom/nginx.conf\""} {
		if !strings.Contains(diff.String(), want) {
			t.Errorf("diff lacks %q:\n%s", want, &diff)
		}
	}
	requireMissing(t, filepath.Dir(custom))
	requireMissing(t, path)

	if err := runWithDiff(ComposeFiles{Output: path}, "nginx-proxy", "", overrides, false, &diff); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readFixture(t, path), "./custom/nginx.conf") ||
		!strings.Contains(readFixture(t, custom), "proxy_pass") {
		t.Fatal("Compose does not reference the generated proxy config")
	}

	writeFixture(t, custom, "# existing user config\n")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := runWithDiff(ComposeFiles{Output: path}, "nginx-proxy", "", overrides, false, &diff); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("want artifact collision, got %v", err)
	}
	requireMissing(t, path)
	if got := readFixture(t, custom); got != "# existing user config\n" {
		t.Fatal("existing artifact was overwritten")
	}
}

func TestArtifactCannotEscapeProject(t *testing.T) {
	for _, path := range []string{"../outside", "./linked", "./inside"} {
		t.Run(path, func(t *testing.T) {
			project, outside := t.TempDir(), t.TempDir()
			if err := os.Symlink(outside, filepath.Join(project, "linked")); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			if err := os.Mkdir(filepath.Join(project, "inside"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(outside, "missing"), filepath.Join(project, "inside", "nginx.conf")); err != nil {
				t.Fatal(err)
			}

			compose := filepath.Join(project, "compose.yaml")
			for _, dryRun := range []bool{false, true} {
				if err := runWithDiff(ComposeFiles{Output: compose}, "nginx-proxy", "", map[string]any{"config_dir": path}, dryRun, &bytes.Buffer{}); err == nil {
					t.Fatalf("accepted unsafe artifact path %q", path)
				}
			}

			requireMissing(t, compose)
			requireMissing(t, filepath.Join(outside, "nginx.conf"))
			requireMissing(t, filepath.Join(outside, "missing"))
		})
	}
}

func TestRenderErrorsAndSecretsDoNotWrite(t *testing.T) {
	catalog := t.TempDir()
	dir := filepath.Join(catalog, "private")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(dir, "preset.yaml"), "format_version: 1\nid: private\ncompose: service.tmpl\nparameters:\n  token: {type: string, required: true, secret: true}\nfiles:\n  config: {source: config.tmpl, path: private/config.txt}\n")
	writeFixture(t, filepath.Join(dir, "service.tmpl"), "services:\n  private:\n    image: example\n    environment:\n      TOKEN: {{ quote .Params.token }}\n")
	config := filepath.Join(dir, "config.tmpl")
	writeFixture(t, config, "token={{ .Params.token }}\n")

	project := t.TempDir()
	compose := filepath.Join(project, "compose.yaml")
	original := "services: {old: {image: busybox, environment: [OLD=existing-private]}}\n"
	writeFixture(t, compose, original)

	const token = "user-private-value"
	options := map[string]any{"token": token}
	var diff bytes.Buffer
	if err := runWithDiff(ComposeFiles{Output: compose}, "private", catalog, options, true, &diff); err != nil {
		t.Fatal(err)
	}

	for _, value := range []string{"user-private-value", "existing-private"} {
		if strings.Contains(diff.String(), value) {
			t.Fatalf("dry-run leaked a secret: %s", &diff)
		}
	}
	if !strings.Contains(diff.String(), "+++ b/private/config.txt") || !strings.Contains(diff.String(), "+[redacted]") {
		t.Fatalf("missing redacted artifact diff: %s", &diff)
	}
	requireMissing(t, filepath.Join(project, "private"))

	writeFixture(t, config, "token={{ .Params.token }}\n{{ .Params.unknown }}\n")
	for _, dryRun := range []bool{false, true} {
		diff.Reset()
		err := runWithDiff(ComposeFiles{Output: compose}, "private", catalog, options, dryRun, &diff)
		if err == nil || !strings.Contains(err.Error(), `template "config.tmpl": cannot execute template at line 2`) ||
			strings.Contains(err.Error(), token) || strings.Contains(err.Error(), ".Params.unknown") || diff.Len() != 0 {
			t.Fatalf("want safe render error and no output, got %v and %q", err, &diff)
		}
	}

	requireMissing(t, filepath.Join(project, "private"))
	if got := readFixture(t, compose); got != original {
		t.Fatal("Compose changed after render failure")
	}
}

func TestApplyRollsBackWhenComposeCreationFails(t *testing.T) {
	t.Run("journal", func(t *testing.T) { testRollbackComposeCreation(t, writeOptions{}) })
	t.Run("no history", func(t *testing.T) { testRollbackComposeCreation(t, writeOptions{noHistory: true}) })
}

func testRollbackComposeCreation(t *testing.T, opts writeOptions) {
	project := t.TempDir()
	root, err := os.OpenRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	// A file appears after preflight. The final exclusive Compose write must fail.
	compose := filepath.Join(project, "compose.yaml")
	writeFixture(t, compose, "another writer's content\n")
	files := []preset.File{{Path: "custom/one.conf", Data: []byte("first")}, {Path: "two.conf", Data: []byte("second")}}

	records := []cleanupRecord{
		{Compose: []string{"compose.yaml"}, Services: []string{"app"}, Files: []ownedFile{{Path: files[0].Path}}},
		{Compose: []string{"compose.yaml"}, Services: []string{"other"}, Files: []ownedFile{{Path: files[1].Path}}},
	}
	target := composeSnapshot{name: "compose.yaml"}
	if applied, err := apply(root, target, nil, []byte("replacement"), files, false, historyEntry(history.Add, target, 3, nil), opts, records...); applied || !errors.Is(err, os.ErrExist) {
		t.Fatalf("want failed Compose write, got %v", err)
	}

	requireMissing(t, filepath.Join(project, "custom"))
	requireMissing(t, filepath.Join(project, "two.conf"))
	requireMissing(t, filepath.Join(project, cleanupRecordsDir))
	requireMissing(t, filepath.Join(project, lockName))
	journal, err := History(project)
	if err != nil || len(journal.Entries) != 0 {
		t.Fatalf("rolled-back change in history: %+v, %v", journal, err)
	}
	if got := readFixture(t, compose); got != "another writer's content\n" {
		t.Fatal("rollback touched another writer's file")
	}
}

func writeFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFixture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func requireMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected %s to be missing, got %v", path, err)
	}
}

func runWithDiff(paths ComposeFiles, id, presetDir string, overrides map[string]any, dryRun bool, diff *bytes.Buffer) error {
	result, err := Run(paths, id, presetDir, overrides, Options{}, dryRun)
	diff.WriteString(result.Diff)
	return err
}

func TestConfirmedAddRejectsChangesAfterPreview(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "compose.yaml")
	original := "services:\n  app:\n    image: alpine:3\n"
	writeFixture(t, path, original)

	loaded, err := preset.Load("nginx-proxy", "")
	if err != nil {
		t.Fatal(err)
	}
	defer loaded.Close()

	edited := original + "# edited after preview\n"
	_, err = RunConfirmed(ComposeFiles{Output: path}, loaded, map[string]any{"config_dir": "./custom"}, Options{}, func(plan ChangeResult) (bool, error) {
		if plan.Status != Planned || !strings.Contains(plan.Diff, "+++ b/custom/nginx.conf") {
			t.Fatalf("expected a plan for Compose and its artifact, got %+v", plan)
		}
		requireMissing(t, filepath.Join(root, "custom"))
		writeFixture(t, path, edited)
		return true, nil
	})
	if err == nil || !strings.Contains(err.Error(), "changed while preparing the update") {
		t.Fatalf("expected a stale-plan error, got %v", err)
	}
	if got := readFixture(t, path); got != edited {
		t.Fatal("apply overwrote a change made during confirmation")
	}
	requireMissing(t, filepath.Join(root, "custom"))
}
