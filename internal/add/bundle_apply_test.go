package add

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rdt/internal/history"
)

func TestApplyBundleOptInAndExactReplay(t *testing.T) {
	requests := []PresetRequest{{ID: "redis"}, {ID: "caddy", Overrides: map[string]any{"publish": false}}}
	input := newBundleApplyFixture(t, func() []PresetRequest { return requests })
	dir := filepath.Dir(input.Paths.Output)
	const unmanaged = "services:\n  app:\n    image: alpine\n    environment:\n      KEY: local-environment-value\n"
	writeFixture(t, input.Paths.Output, unmanaged)
	writeFixture(t, filepath.Join(dir, ".env"), "LOCAL=retained-environment-value\n")

	plan, err := ApplyBundle(input, BundleApplyOptions{})
	if err != nil || !bundleHasStatus(plan, BundleCreate) {
		t.Fatalf("initial apply: %+v, %v", plan, err)
	}
	companion := filepath.Join(dir, "caddy", "Caddyfile")
	companionBefore := bundleApplyRead(t, companion)
	companionInfo, err := os.Stat(companion)
	if err != nil {
		t.Fatal(err)
	}
	created := bundleApplyRead(t, input.Paths.Output)
	const oldImage = "redis:8-alpine"
	const newImage = "redis:7-alpine"
	withComments := bytes.Replace(created, []byte(`image: "`+oldImage+`"`), []byte(`image: "`+oldImage+`" # keep this note`), 1)
	if bytes.Equal(withComments, created) {
		t.Fatalf("could not locate managed image: %s", created)
	}
	writeFixture(t, input.Paths.Output, string(withComments))
	requests[0].Overrides = map[string]any{"image": newImage}

	plan, err = ApplyBundle(input, BundleApplyOptions{})
	if err == nil || !strings.Contains(err.Error(), "--update") || !bundleHasStatus(plan, BundleUpdate) {
		t.Fatalf("apply without opt-in: %+v, %v", plan, err)
	}
	if after := bundleApplyRead(t, input.Paths.Output); !bytes.Equal(after, withComments) {
		t.Fatalf("refused apply changed Compose: %s", after)
	}
	plan, err = ApplyBundle(input, BundleApplyOptions{Update: true})
	if err != nil || !bundleHasStatus(plan, BundleUpdate) {
		t.Fatalf("managed update: %+v, %v", plan, err)
	}
	expected := bytes.Replace(withComments, []byte(oldImage), []byte(newImage), 1)
	if after := bundleApplyRead(t, input.Paths.Output); !bytes.Equal(after, expected) {
		t.Fatalf("managed update changed surrounding Compose bytes: %s", after)
	}
	if after := bundleApplyRead(t, companion); !bytes.Equal(after, companionBefore) {
		t.Fatalf("managed update changed companion: %s", after)
	}
	if after := bundleApplyRead(t, filepath.Join(dir, ".env")); string(after) != "LOCAL=retained-environment-value\n" {
		t.Fatalf("managed update changed .env: %s", after)
	}
	state, err := History(dir)
	if err != nil || len(state.Entries) != 2 {
		t.Fatalf("apply history: %+v, %v", state, err)
	}
	for _, entry := range state.Entries {
		if entry.Status != history.Committed || entry.Operation != history.BundleApply || entry.Reversible {
			t.Fatalf("unexpected apply history entry: %+v", entry)
		}
	}
	requireMissing(t, filepath.Join(dir, cleanupRecordsDir))

	noWrites := map[string]os.FileInfo{companion: companionInfo}
	for _, name := range []string{input.Paths.Output, filepath.Join(state.StateDir, "history.sqlite3")} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		noWrites[name] = info
	}
	plan, err = ApplyBundle(input, BundleApplyOptions{})
	if err != nil || plan.HasDrift() {
		t.Fatalf("identical replay: %+v, %v", plan, err)
	}
	for name, before := range noWrites {
		after, err := os.Stat(name)
		if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
			t.Fatalf("replay rewrote %s: %v", name, err)
		}
	}
	state, err = History(dir)
	if err != nil || len(state.Entries) != 2 {
		t.Fatalf("replay retained history: %+v, %v", state, err)
	}
}

func TestApplyBundleKeepsUnmanagedAndManuallyEditedResources(t *testing.T) {
	requests := []PresetRequest{{ID: "redis"}, {ID: "caddy", Overrides: map[string]any{"publish": false}}}
	input := newBundleApplyFixture(t, func() []PresetRequest { return requests })
	dir := filepath.Dir(input.Paths.Output)
	if _, err := ApplyBundle(input, BundleApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	created := bundleApplyRead(t, input.Paths.Output)
	apply := func(status BundlePlanStatus) {
		t.Helper()
		before := bundleApplyRead(t, input.Paths.Output)
		report, err := ApplyBundle(input, BundleApplyOptions{Update: true})
		if err == nil || !bundleHasStatus(report, status) {
			t.Fatalf("wanted refusal with %s: %+v, %v", status, report, err)
		}
		if after := bundleApplyRead(t, input.Paths.Output); !bytes.Equal(after, before) {
			t.Fatalf("refused plan changed Compose: %s", after)
		}
	}

	requests[0].Overrides = map[string]any{"publish": true, "port": int64(6380)}
	apply(BundleConflict)
	requests[0].Overrides = nil
	requests = append(requests[1:], PresetRequest{ID: "postgres"})
	apply(BundleRemoved)
	requests = []PresetRequest{{ID: "redis"}, requests[0]}
	companion := filepath.Join(dir, "caddy", "Caddyfile")
	writeFixture(t, companion, "# retain the user's changes\n")
	apply(BundleManualEdit)
	if after := bundleApplyRead(t, companion); string(after) != "# retain the user's changes\n" {
		t.Fatalf("refused plan changed companion: %s", after)
	}
	if after := bundleApplyRead(t, input.Paths.Output); !bytes.Equal(after, created) {
		t.Fatalf("refused plan changed volumes or services: %s", after)
	}

	other := input
	other.Path = filepath.Join(dir, "another-bundle.yaml")
	writeFixture(t, other.Path, "unrelated identity\n")
	if plan, err := ApplyBundle(other, BundleApplyOptions{Update: true}); err == nil || !bundleHasStatus(plan, BundleConflict) {
		t.Fatalf("different source claimed existing resources: %+v, %v", plan, err)
	}
	state, err := History(dir)
	if err != nil || len(state.Entries) != 1 {
		t.Fatalf("refused applies left history: %+v, %v", state, err)
	}
}

func TestApplyBundleRechecksTheProposalUnderLock(t *testing.T) {
	for _, change := range []string{"rendered bundle", "Compose target"} {
		t.Run(change, func(t *testing.T) {
			calls := 0
			input := newBundleApplyFixture(t, nil)
			input.Load = func(_ string) ([]PresetRequest, error) {
				calls++
				request := PresetRequest{ID: "redis"}
				if calls == 2 {
					if change == "Compose target" {
						writeFixture(t, input.Paths.Output, "services: {local: {image: alpine}}\n")
					} else {
						request.Overrides = map[string]any{"image": "redis:7-alpine"}
					}
				}
				return []PresetRequest{request}, nil
			}
			plan, err := ApplyBundle(input, BundleApplyOptions{})
			if err == nil || !bundleHasStatus(plan, BundleCreate) || calls != 2 {
				t.Fatalf("stale apply: calls=%d, plan=%+v, err=%v", calls, plan, err)
			}
			dir := filepath.Dir(input.Paths.Output)
			if change == "Compose target" {
				if after := bundleApplyRead(t, input.Paths.Output); string(after) != "services: {local: {image: alpine}}\n" {
					t.Fatalf("stale plan replaced the new target: %s", after)
				}
			} else {
				requireMissing(t, input.Paths.Output)
			}
			requireMissing(t, filepath.Join(dir, lockName))
			state, err := History(dir)
			if err != nil || len(state.Entries) != 0 {
				t.Fatalf("stale apply left history: %+v, %v", state, err)
			}
			requireMissing(t, state.StateDir)
		})
	}
}

func TestApplyBundleSerializesWriters(t *testing.T) {
	input := newBundleApplyFixture(t, func() []PresetRequest { return []PresetRequest{{ID: "redis"}} })
	started, release, completed := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	first := input
	calls := 0
	first.Load = func(path string) ([]PresetRequest, error) {
		calls++
		if calls == 2 {
			close(started)
			<-release
		}
		return input.Load(path)
	}
	go func() {
		_, err := ApplyBundle(first, BundleApplyOptions{})
		completed <- err
	}()
	select {
	case err := <-completed:
		t.Fatalf("first writer failed before holding the lock: %v", err)
	case <-started:
	}
	_, otherErr := ApplyBundle(input, BundleApplyOptions{})
	close(release)
	if firstErr := <-completed; firstErr != nil {
		t.Fatalf("first writer: %v", firstErr)
	}
	if otherErr == nil || !strings.Contains(otherErr.Error(), "lock Compose project") {
		t.Fatalf("concurrent writer bypassed project lock: %v", otherErr)
	}
	if replay, err := ApplyBundle(input, BundleApplyOptions{}); err != nil || replay.HasDrift() {
		t.Fatalf("replay after serialized write: %+v, %v", replay, err)
	}
	state, err := History(filepath.Dir(input.Paths.Output))
	if err != nil || len(state.Entries) != 1 {
		t.Fatalf("concurrent write history: %+v, %v", state, err)
	}
}

func TestManagedBundleApplyRollback(t *testing.T) {
	testManagedBundleApplyRollback(t, "")
}

func TestManagedBundleApplyRollbackKeepsChangedCompanions(t *testing.T) {
	for _, change := range []string{"edit", "replace"} {
		t.Run(change, func(t *testing.T) {
			testManagedBundleApplyRollback(t, change)
		})
	}
}

func testManagedBundleApplyRollback(t *testing.T, companionChange string) {
	t.Helper()
	input := newBundleApplyFixture(t, func() []PresetRequest {
		return []PresetRequest{{ID: "caddy", Overrides: map[string]any{"publish": false}}}
	})
	dir := filepath.Dir(input.Paths.Output)
	companion := filepath.Join(dir, "caddy", "Caddyfile")
	const original = "services: {app: {image: alpine}}\n"
	const localEdit = "# local companion change\n"
	writeFixture(t, input.Paths.Output, original)
	project, err := input.Paths.open()
	if err != nil {
		t.Fatal(err)
	}
	defer project.root.Close()
	plan, _, err := readManagedBundlePlan(project, input)
	if err != nil {
		t.Fatal(err)
	}
	verifyCalls := 0
	failure := errors.New("publication verification failed")
	managed := managedWrite{ownership: plan.managedOwnership, verify: func() error {
		verifyCalls++
		if verifyCalls == 2 {
			switch companionChange {
			case "edit":
				writeFixture(t, companion, localEdit)
			case "replace":
				replacement := filepath.Join(dir, "caddy", "replacement")
				writeFixture(t, replacement, localEdit)
				if err := os.Rename(replacement, companion); err != nil {
					t.Fatal(err)
				}
			}
			return failure
		}
		return nil
	}}
	changes := plan.changes
	entry := historyEntry(history.BundleApply, project.target, 1+len(changes.files), nil)
	applied, err := withProjectWriteLock(project.root, func() (bool, error) {
		return applyLocked(project.root, project.target, nil, changes.compose, changes.files, plan.secret, entry, writeOptions{managed: &managed})
	})
	if applied || !errors.Is(err, failure) {
		t.Fatalf("rollback: applied=%v, error=%v", applied, err)
	}
	requireMissing(t, filepath.Join(dir, lockName))
	if after := bundleApplyRead(t, input.Paths.Output); string(after) != original {
		t.Fatalf("rollback changed existing Compose: %s", after)
	}
	state, err := History(dir)
	if err != nil {
		t.Fatal(err)
	}
	if companionChange == "" {
		requireMissing(t, filepath.Dir(companion))
		if len(state.Entries) != 0 {
			t.Fatalf("rollback left history: %+v", state)
		}
		if plan, err := ApplyBundle(input, BundleApplyOptions{}); err != nil || !bundleHasStatus(plan, BundleCreate) {
			t.Fatalf("retry after rollback: %+v, %v", plan, err)
		}
		return
	}
	if after := bundleApplyRead(t, companion); string(after) != localEdit {
		t.Fatalf("rollback changed the user's companion: %s", after)
	}
	if len(state.Entries) != 1 || state.Entries[0].Status != history.Interrupted {
		t.Fatalf("partial rollback should remain visible in history: %+v", state)
	}
	if plan, err := ApplyBundle(input, BundleApplyOptions{}); err == nil || !bundleHasStatus(plan, BundleConflict) {
		t.Fatalf("retry must keep the user's companion unmanaged: %+v, %v", plan, err)
	}
}

func TestManagedBundleRechecksComposeAfterCompanionVerification(t *testing.T) {
	input := newBundleApplyFixture(t, func() []PresetRequest {
		return []PresetRequest{{ID: "redis"}}
	})
	const edited = "services: {app: {image: alpine:3.21}}\n"
	writeFixture(t, input.Paths.Output, "services: {app: {image: alpine}}\n")
	project, err := input.Paths.open()
	if err != nil {
		t.Fatal(err)
	}
	defer project.root.Close()
	plan, _, err := readManagedBundlePlan(project, input)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	managed := managedWrite{ownership: plan.managedOwnership, verify: func() error {
		calls++
		if calls == 2 {
			writeFixture(t, input.Paths.Output, edited)
		}
		return nil
	}}
	entry := historyEntry(history.BundleApply, project.target, 1, nil)
	applied, err := withProjectWriteLock(project.root, func() (bool, error) {
		return applyLocked(project.root, project.target, nil, plan.changes.compose, nil, false, entry, writeOptions{managed: &managed})
	})
	if applied || err == nil || calls != 2 || string(bundleApplyRead(t, input.Paths.Output)) != edited {
		t.Fatalf("final verification missed an external edit: applied=%v, error=%v", applied, err)
	}
}

func TestManagedBundleImageUpdateKeepsHardLinkedComposeAlias(t *testing.T) {
	image := "redis:8-alpine"
	input := newBundleApplyFixture(t, func() []PresetRequest {
		return []PresetRequest{{ID: "redis", Overrides: map[string]any{"image": image}}}
	})
	if _, err := ApplyBundle(input, BundleApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(filepath.Dir(input.Paths.Output), "linked.yaml")
	if err := os.Link(input.Paths.Output, alias); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	old := bundleApplyRead(t, alias)
	image = "redis:7-alpine"
	if report, err := ApplyBundle(input, BundleApplyOptions{Update: true}); err != nil || !bundleHasStatus(report, BundleUpdate) {
		t.Fatalf("apply while an existing alias points to the original Compose file: %+v, %v", report, err)
	}
	if after := bundleApplyRead(t, alias); !bytes.Equal(after, old) {
		t.Fatalf("updating Compose changed the hard-linked alias: %s", after)
	}
	if updated := bundleApplyRead(t, input.Paths.Output); !bytes.Contains(updated, []byte(image)) {
		t.Fatalf("managed Compose target was not updated: %s", updated)
	}
}

func TestManagedBundleApplyRecoversOnlyVerifiedPublication(t *testing.T) {
	for _, changed := range []bool{false, true} {
		name := "verified publication"
		if changed {
			name = "replaced companion"
		}
		t.Run(name, func(t *testing.T) {
			input := newBundleApplyFixture(t, func() []PresetRequest {
				return []PresetRequest{{ID: "caddy", Overrides: map[string]any{"publish": false}}}
			})
			stageManagedBundlePublication(t, input, changed)
			dir := filepath.Dir(input.Paths.Output)
			plan, applyErr := ApplyBundle(input, BundleApplyOptions{})
			state, err := History(dir)
			if err != nil || len(state.Entries) != 1 {
				t.Fatalf("recovered history: %+v, %v", state, err)
			}
			if changed {
				if applyErr == nil || !bundleHasStatus(plan, BundleConflict) || state.Entries[0].Status != history.Interrupted {
					t.Fatalf("replaced companion should prevent ownership: %+v, history=%+v, err=%v", plan, state.Entries[0], applyErr)
				}
			} else if applyErr != nil || plan.HasDrift() || state.Entries[0].Status != history.Committed {
				t.Fatalf("verified publication should recover ownership: %+v, history=%+v, err=%v", plan, state.Entries[0], applyErr)
			}
		})
	}
}

func TestApplyBundleRejectsItsSourceAsComposeTarget(t *testing.T) {
	input := newBundleApplyFixture(t, func() []PresetRequest { return []PresetRequest{{ID: "redis"}} })
	writeFixture(t, input.Path, "services: {}\n")
	input.Paths.Output = input.Path
	if _, err := PlanBundle(input); err == nil || !strings.Contains(err.Error(), "must be distinct") {
		t.Fatalf("planning changes to the source file should fail: %v", err)
	}
	if _, err := ApplyBundle(input, BundleApplyOptions{}); err == nil || !strings.Contains(err.Error(), "must be distinct") {
		t.Fatalf("applying to the source file should fail: %v", err)
	}
	if after := bundleApplyRead(t, input.Path); string(after) != "services: {}\n" {
		t.Fatalf("bundle source changed: %s", after)
	}
}

func stageManagedBundlePublication(t *testing.T, input ManagedBundleInput, replaceCompanion bool) {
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
	changes := plan.changes
	if len(changes.files) != 1 {
		t.Fatalf("expected one generated companion: %+v", plan.report)
	}
	target := project.target.name
	entry := historyEntry(history.BundleApply, project.target, 2, nil)
	entry.Before = journal.Fingerprint(target, nil, false)
	entry.After = journal.Fingerprint(target, changes.compose, true)
	entry.Companions = companionManifest(journal, nil, changes.files)
	if err := journal.BeginManaged(&entry, nil, plan.managedOwnership(journal)); err != nil {
		t.Fatal(err)
	}
	var created []string
	file := changes.files[0]
	name := filepath.FromSlash(file.Path)
	if err := createParents(project.root, filepath.Dir(name), &created); err != nil {
		t.Fatal(err)
	}
	if err := writeNew(project.root, name, file.Data, 0o644, &created, func(f *os.File) error {
		return journal.BindCompanion(&entry.Companions.Files[0], f)
	}); err != nil {
		t.Fatal(err)
	}
	if err := writeNew(project.root, target, changes.compose, 0o644, &created, func(f *os.File) error {
		return journal.BindPublication(entry, f)
	}); err != nil {
		t.Fatal(err)
	}
	if replaceCompanion {
		replacement := filepath.Join(filepath.Dir(name), "replacement")
		if err := writeNew(project.root, replacement, file.Data, 0o644, &created, nil); err != nil {
			t.Fatal(err)
		}
		if err := project.root.Rename(replacement, name); err != nil {
			t.Fatal(err)
		}
	}
}

func newBundleApplyFixture(t *testing.T, requests func() []PresetRequest) ManagedBundleInput {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	path := filepath.Join(dir, "bundle.yaml")
	writeFixture(t, path, "bundle fixture\n")
	var load func(string) ([]PresetRequest, error)
	if requests != nil {
		load = func(_ string) ([]PresetRequest, error) { return requests(), nil }
	}
	return ManagedBundleInput{Path: path, Paths: ComposeFiles{Output: filepath.Join(dir, "compose.yaml")}, Load: load}
}

func bundleHasStatus(plan BundlePlan, status BundlePlanStatus) bool {
	return slices.ContainsFunc(plan.Resources, func(resource BundlePlanResource) bool {
		return resource.Status == status
	})
}

func bundleApplyRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
