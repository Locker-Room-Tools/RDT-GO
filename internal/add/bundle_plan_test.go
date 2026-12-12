package add

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rdt/internal/history"
)

const bundlePlanCompose = `services:
  web:
    image: nginx:1.27-alpine
    environment:
      MODE: default
      DETAIL: stable
volumes:
  web-data: {}
`

func TestBundlePlanUsesManagedBaseline(t *testing.T) {
	input, template := bundlePlanFixture(t)
	plan := mustPlanBundle(t, input)
	assertBundleStatuses(t, plan, BundleCreate, BundleCreate, BundleCreate)
	if _, err := os.Stat(input.Paths.Output); !os.IsNotExist(err) {
		t.Fatalf("preview created a Compose file: %v", err)
	}
	project, err := input.Paths.open()
	if err != nil {
		t.Fatal(err)
	}
	journal, err := history.Open(project.root, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(journal.Directory); !os.IsNotExist(err) {
		t.Fatalf("preview created state: %v", err)
	}
	journal.Close()
	project.root.Close()
	seedManagedBundlePlan(t, input)

	const local = `# Keep this comment.
services:
  auxiliary:
    image: busybox:1
  web:
    image: 'nginx:1.27-alpine' # Keep this too.
    environment:
      DETAIL: 'stable'
      MODE: default
volumes: {web-data: {}}
x-local: edit
`
	writeBundlePlanFixture(t, input.Paths.Output, local)
	plan = mustPlanBundle(t, input)
	assertBundleStatuses(t, plan, BundleUnchanged, BundleUnchanged, BundleUnchanged)
	if plan.HasDrift() {
		t.Fatal("an identical replay with comments and other local resources reports drift")
	}

	const newImage = "nginx:1.28-alpine"
	writeBundlePlanFixture(t, template, strings.Replace(bundlePlanCompose, "nginx:1.27-alpine", newImage, 1))
	input.Diff = true
	plan = mustPlanBundle(t, input)
	assertBundleStatuses(t, plan, BundleUnchanged, BundleUpdate, BundleUnchanged)
	if plan.Resources[1].Diff != "- image: <redacted>\n+ image: <redacted>" {
		t.Fatalf("custom image diff: %+v", plan.Resources[1])
	}
	if !plan.HasDrift() {
		t.Fatal("a managed image update did not report drift")
	}
	output, err := os.ReadFile(input.Paths.Output)
	if err != nil || string(output) != local {
		t.Fatalf("plan changed the project: %v", err)
	}

	writeBundlePlanFixture(t, template, strings.Replace(bundlePlanCompose, "DETAIL: stable", "DETAIL: new", 1))
	assertBundleStatuses(t, mustPlanBundle(t, input), BundleUnchanged, BundleConflict, BundleUnchanged)

	writeBundlePlanFixture(t, input.Paths.Output, strings.Replace(local, "MODE: default", "MODE: user", 1))
	writeBundlePlanFixture(t, filepath.Join(filepath.Dir(input.Paths.Output), "web.conf"), "manually edited\n")
	assertBundleStatuses(t, mustPlanBundle(t, input), BundleManualEdit, BundleManualEdit, BundleUnchanged)
}

func TestBundlePlanRenamesAndUnownedCollisions(t *testing.T) {
	input, template := bundlePlanFixture(t)
	writeBundlePlanFixture(t, input.Paths.Output, bundlePlanCompose)
	assertBundleStatuses(t, mustPlanBundle(t, input), BundleCreate, BundleConflict, BundleConflict)
	if err := os.Remove(input.Paths.Output); err != nil {
		t.Fatal(err)
	}
	seedManagedBundlePlan(t, input)

	changed := input
	changed.Profile = "other"
	assertBundleStatuses(t, mustPlanBundle(t, changed), BundleConflict, BundleConflict, BundleConflict)
	changed = input
	changed.Path = filepath.Join(filepath.Dir(input.Path), "moved.yaml")
	writeBundlePlanFixture(t, changed.Path, "format_version: 1\npresets: [{id: web}]\n")
	assertBundleStatuses(t, mustPlanBundle(t, changed), BundleConflict, BundleConflict, BundleConflict)

	changed = input
	changed.PresetDir = filepath.Join(t.TempDir(), "other-catalog")
	writeBundlePlanCatalog(t, changed.PresetDir, bundlePlanCompose, "baseline\n")
	assertBundleStatuses(t, mustPlanBundle(t, changed), BundleConflict, BundleConflict, BundleConflict)

	writeBundlePlanFixture(t, template, strings.Replace(bundlePlanCompose, "  web:", "  renamed:", 1))
	plan := mustPlanBundle(t, input)
	assertBundleStatuses(t, plan, BundleUnchanged, BundleCreate, BundleUnchanged, BundleRemoved)
	if plan.Resources[1].Target != "renamed" || plan.Resources[3].Kind != "service" {
		t.Fatalf("plan did not identify a service addition and removal: %+v", plan.Resources)
	}
}

func TestBundlePlanRedactsSecretRenderedNames(t *testing.T) {
	input, template := bundlePlanFixture(t)
	input.Diff = true
	const value = "secret-resource-token"
	manifest := `format_version: 1
id: web
compose: compose.yaml.tmpl
parameters:
  token:
    type: string
    secret: true
`
	writeBundlePlanFixture(t, filepath.Join(filepath.Dir(template), "preset.yaml"), manifest)
	writeBundlePlanFixture(t, template, `services:
  {{ .Params.token }}:
    image: nginx:1.27-alpine
    environment:
      TOKEN: {{ .Params.token }}
`)
	input.Load = func(string) ([]PresetRequest, error) {
		return []PresetRequest{{ID: "web", Overrides: map[string]any{"token": value}}}, nil
	}
	plan := mustPlanBundle(t, input)
	assertBundleStatuses(t, plan, BundleCreate)
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Resources[0].Diff != "+ image: <redacted>" || plan.Resources[0].Target != "<redacted>" || strings.Contains(string(data), value) {
		t.Fatalf("plan exposed rendered secret input: %s", data)
	}
}

func TestBundlePlanRejectsRetargetedSource(t *testing.T) {
	input, _ := bundlePlanFixture(t)
	canonical, err := canonicalBundlePath(input.Path)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(filepath.Dir(input.Path), "bundle-link.yaml")
	if err := os.Symlink(input.Path, link); err != nil {
		t.Skipf("cannot create bundle symlink: %v", err)
	}
	other := filepath.Join(filepath.Dir(input.Path), "other.yaml")
	writeBundlePlanFixture(t, other, "format_version: 1\npresets: [{id: web}]\n")
	load := input.Load
	input.Path = link
	input.Load = func(path string) ([]PresetRequest, error) {
		if path != canonical {
			t.Fatalf("loader received %q, want %q", path, canonical)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(other, link); err != nil {
			t.Fatal(err)
		}
		return load(path)
	}
	if _, err := PlanBundle(input); err == nil || !strings.Contains(err.Error(), "source path changed") {
		t.Fatalf("plan accepted a retargeted bundle source: %v", err)
	}
}

func TestBundlePlanLeavesPendingManagedApplyForRecovery(t *testing.T) {
	input, _ := bundlePlanFixture(t)
	project, err := input.Paths.open()
	if err != nil {
		t.Fatal(err)
	}
	defer project.root.Close()
	journal, err := history.Open(project.root, true)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	compiled, err := project.planBundle(input, journal)
	if err != nil {
		t.Fatal(err)
	}
	entry := history.Entry{Operation: history.BundleApply, Target: project.target.name, FileCount: 2}
	if err := journal.BeginManaged(&entry, nil, compiled.managedOwnership(journal)); err != nil {
		t.Fatal(err)
	}
	if _, err := PlanBundle(input); err == nil || !strings.Contains(err.Error(), "rdt history") {
		t.Fatalf("plan did not identify a pending managed publication: %v", err)
	}
	entries, err := journal.Entries()
	if err != nil || len(entries) != 1 || entries[0].Status != history.Pending {
		t.Fatalf("preview changed pending managed publication: %v, %v", entries, err)
	}
}

func bundlePlanFixture(t *testing.T) (ManagedBundleInput, string) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	project := t.TempDir()
	catalog := t.TempDir()
	source := filepath.Join(project, "bundle.yaml")
	writeBundlePlanFixture(t, source, "format_version: 1\npresets: [{id: web}]\n")
	template := writeBundlePlanCatalog(t, catalog, bundlePlanCompose, "baseline\n")
	return ManagedBundleInput{
		Paths: ComposeFiles{Output: filepath.Join(project, "compose.yaml")}, Path: source, PresetDir: catalog,
		Load: func(path string) ([]PresetRequest, error) {
			file, err := os.Open(path)
			if err != nil {
				return nil, err
			}
			defer file.Close()
			return ParseBundle(file)
		},
	}, template
}

func writeBundlePlanCatalog(t *testing.T, catalog, compose, companion string) string {
	t.Helper()
	directory := filepath.Join(catalog, "web")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBundlePlanFixture(t, filepath.Join(directory, "preset.yaml"), `format_version: 1
id: web
compose: compose.yaml.tmpl
files:
  web_config:
    source: web.conf.tmpl
    path: web.conf
`)
	writeBundlePlanFixture(t, filepath.Join(directory, "web.conf.tmpl"), companion)
	template := filepath.Join(directory, "compose.yaml.tmpl")
	writeBundlePlanFixture(t, template, compose)
	return template
}

func seedManagedBundlePlan(t *testing.T, input ManagedBundleInput) {
	t.Helper()
	project, err := input.Paths.open()
	if err != nil {
		t.Fatal(err)
	}
	defer project.root.Close()
	journal, err := history.Open(project.root, true)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	plan, err := project.planBundle(input, journal)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.canPrepare() {
		t.Fatalf("test seed cannot be applied: %+v", plan.report)
	}
	entry := history.Entry{Operation: history.BundleApply, Target: project.target.name, FileCount: len(plan.changes.files) + 1}
	if err := journal.BeginManaged(&entry, nil, plan.managedOwnership(journal)); err != nil {
		t.Fatal(err)
	}
	writeBundlePlanFixture(t, input.Paths.Output, string(plan.changes.compose))
	for _, file := range plan.changes.files {
		writeBundlePlanFixture(t, filepath.Join(filepath.Dir(input.Paths.Output), file.Path), string(file.Data))
	}
	if err := journal.Finish(entry.ID, history.Committed); err != nil {
		t.Fatal(err)
	}
}

func writeBundlePlanFixture(t *testing.T, path, value string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustPlanBundle(t *testing.T, input ManagedBundleInput) BundlePlan {
	t.Helper()
	plan, err := PlanBundle(input)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func assertBundleStatuses(t *testing.T, plan BundlePlan, want ...BundlePlanStatus) {
	t.Helper()
	var got []BundlePlanStatus
	for _, resource := range plan.Resources {
		got = append(got, resource.Status)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("plan statuses = %v, want %v. Resources = %+v", got, want, plan.Resources)
	}
}
