package history

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openManagedTestJournal(t *testing.T, root *os.Root, create bool) *Journal {
	t.Helper()
	j, err := Open(root, create)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	return j
}

func managedTestBundle(j *Journal, source, compose, profile, path, revision, content string) ManagedBundle {
	const kind = "service"
	bundleID, instanceID := j.ManagedIdentity(source, compose, profile)
	return ManagedBundle{
		BundleID: bundleID, InstanceID: instanceID, Compose: compose,
		Revision: j.ManagedRevision(revision), Integrity: j.ManagedIntegrity(content),
		Resources: []ManagedResource{{
			InstanceID: j.ManagedInstance(instanceID, "database"), Kind: kind,
			Path: j.ManagedResourcePath(compose, kind, path), Fingerprint: j.ManagedFingerprint(compose, kind, path, []byte(content)),
			Revision: j.ManagedRevision(revision), Integrity: j.ManagedIntegrity(content),
		}},
	}
}

func requireManagedBundle(t *testing.T, j *Journal, want ManagedBundle) {
	t.Helper()
	got, found, err := j.ManagedBundle(want.InstanceID)
	if err != nil || !found || !equalManagedBundle(got, want) {
		t.Fatalf("managed baseline = %+v, found = %t, error = %v", got, found, err)
	}
}

func stageManagedTestBundle(t *testing.T, j *Journal, baseline *ManagedBundle, bundle ManagedBundle) Entry {
	t.Helper()
	e := Entry{Operation: BundleApply, Target: bundle.Compose, FileCount: 1}
	if err := j.BeginManaged(&e, baseline, bundle); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestManagedOwnershipReadDoesNotCreateState(t *testing.T) {
	root := testRoot(t)
	j := openManagedTestJournal(t, root, false)
	bundleID, instanceID := j.ManagedIdentity("bundle.yaml", "compose.yaml", "default")
	if bundleID != "" || instanceID != "" {
		t.Fatal("an absent journal returned persistent identities")
	}
	if _, found, err := j.ManagedBundle(instanceID); found || err != nil {
		t.Fatalf("absent ownership = %t, error = %v", found, err)
	}
	if owners, err := j.ManagedBundles("compose.yaml"); len(owners) != 0 || err != nil {
		t.Fatalf("absent ownership list = %+v, error = %v", owners, err)
	}
	if _, err := os.Stat(j.Directory); !os.IsNotExist(err) {
		t.Fatalf("read-side ownership created state: %v", err)
	}
}

func TestManagedOwnershipUpgradesExistingSchemaAtomically(t *testing.T) {
	for _, legacy := range []struct {
		name    string
		version int
	}{
		{name: "single file", version: singleFileSchemaVersion},
		{name: "companions", version: companionSchemaVersion},
	} {
		t.Run(legacy.name, func(t *testing.T) {
			root := testRoot(t)
			j := openManagedTestJournal(t, root, true)
			previous := Entry{Operation: Add, Target: "compose.yaml", Reversible: true, Inverse: []Range{{Offset: 3, Length: 4}}}
			if legacy.version == companionSchemaVersion {
				previous.Companions = &CompanionSet{Files: []Companion{{Path: "companion.txt"}}}
			}
			if err := j.Begin(&previous); err != nil {
				t.Fatal(err)
			}
			if err := j.Finish(previous.ID, Committed); err != nil {
				t.Fatal(err)
			}
			bundle := managedTestBundle(j, "bundle.yaml", previous.Target, "dev", "db", "rev1", "service data")
			if _, found, err := j.ManagedBundle(bundle.InstanceID); found || err != nil {
				t.Fatalf("old schema returned ownership = %t, error = %v", found, err)
			}
			if _, err := j.db.Exec(`CREATE TRIGGER reject_managed_operation BEFORE INSERT ON operations
				WHEN NEW.operation = 'bundle_apply' BEGIN SELECT RAISE(FAIL, 'test insert failure'); END`); err != nil {
				t.Fatal(err)
			}
			attempt := Entry{Operation: BundleApply, Target: bundle.Compose}
			if err := j.BeginManaged(&attempt, nil, bundle); err == nil || !strings.Contains(err.Error(), "test insert failure") || attempt.ID != 0 {
				t.Fatalf("failed begin left a usable operation: %+v, error = %v", attempt, err)
			}
			if version, err := readManagedSchema(j.db); version != legacy.version || err != nil {
				t.Fatalf("failed begin changed schema to %d: %v", version, err)
			}
			if _, err := j.db.Exec("DROP TRIGGER reject_managed_operation"); err != nil {
				t.Fatal(err)
			}
			entry := stageManagedTestBundle(t, j, nil, bundle)
			if err := j.Finish(entry.ID, Committed); err != nil {
				t.Fatal(err)
			}
			requireManagedBundle(t, j, bundle)
			if version, err := readManagedSchema(j.db); version != managedSchemaVersion || err != nil {
				t.Fatalf("schema after managed commit = %d: %v", version, err)
			}
			entries, err := j.Entries()
			if err != nil || len(entries) != 2 || entries[0].Reversible || entries[0].Operation != BundleApply ||
				entries[1].Status != Committed || !j.SameOperation(entries[1], previous) {
				t.Fatalf("migrated history = %+v, error = %v", entries, err)
			}
		})
	}
}

func TestManagedOwnershipTracksOnlyCommittedPublication(t *testing.T) {
	root := testRoot(t)
	j := openManagedTestJournal(t, root, true)
	const source, compose = "bundle.yaml", "compose.yaml"
	old := managedTestBundle(j, source, compose, "dev", "db", "rev1", "published template")
	next := managedTestBundle(j, source, compose, "dev", "db", "rev2", "changed template")
	first := stageManagedTestBundle(t, j, nil, old)
	if _, found, err := j.ManagedBundle(old.InstanceID); found || err != nil {
		t.Fatalf("pending ownership was visible = %t, error = %v", found, err)
	}
	if err := j.Finish(first.ID, Pending); err == nil {
		t.Fatal("finalization accepted a nonterminal status")
	}
	if err := j.Finish(first.ID, Committed); err != nil {
		t.Fatal(err)
	}
	update := stageManagedTestBundle(t, j, &old, next)
	if err := j.Abort(update.ID); err != nil {
		t.Fatal(err)
	}
	requireManagedBundle(t, j, old)

	update = stageManagedTestBundle(t, j, &old, next)
	if _, err := j.db.Exec(`CREATE TRIGGER reject_status BEFORE UPDATE OF status ON operations
		BEGIN SELECT RAISE(FAIL, 'test status failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := j.Finish(update.ID, Committed); err == nil || !strings.Contains(err.Error(), "test status failure") {
		t.Fatalf("expected a finalization failure: %v", err)
	}
	requireManagedBundle(t, j, old)
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	j = openManagedTestJournal(t, root, false)
	entries, err := j.Entries()
	if err != nil || len(entries) != 2 || entries[0].ID != update.ID || entries[0].Status != Pending {
		t.Fatalf("reopened history = %+v, error = %v", entries, err)
	}
	if _, err := j.db.Exec("DROP TRIGGER reject_status"); err != nil {
		t.Fatal(err)
	}
	if err := j.Finish(update.ID, Interrupted); err != nil {
		t.Fatal(err)
	}
	requireManagedBundle(t, j, old)

	update = stageManagedTestBundle(t, j, &old, next)
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	j = openManagedTestJournal(t, root, false)
	if err := j.Finish(update.ID, Committed); err != nil {
		t.Fatal(err)
	}
	requireManagedBundle(t, j, next)
	stale := Entry{Operation: BundleApply, Target: compose}
	if err := j.BeginManaged(&stale, &old, old); err == nil || !strings.Contains(err.Error(), "changed during planning") {
		t.Fatalf("stale baseline accepted: %v", err)
	}

	for range retain {
		e := Entry{Operation: Add, Target: compose}
		if err := j.Begin(&e); err != nil {
			t.Fatal(err)
		}
		if err := j.Finish(e.ID, Committed); err != nil {
			t.Fatal(err)
		}
	}
	entries, err = j.Entries()
	if err != nil || len(entries) != retain || entries[len(entries)-1].ID <= update.ID {
		t.Fatalf("history did not prune managed operations: count = %d, error = %v", len(entries), err)
	}
	requireManagedBundle(t, j, next)
}

func TestManagedOwnershipAuthenticatesPendingAndLiveState(t *testing.T) {
	root := testRoot(t)
	j := openManagedTestJournal(t, root, true)
	bundle := managedTestBundle(j, "bundle.yaml", "compose.yaml", "dev", "db", "rev1", "service data")
	entry := stageManagedTestBundle(t, j, nil, bundle)
	if _, err := j.db.Exec("UPDATE managed_pending SET proof = '' WHERE operation_id = ?", entry.ID); err != nil {
		t.Fatal(err)
	}
	if err := j.Finish(entry.ID, Committed); err == nil || !strings.Contains(err.Error(), "invalid managed bundle record") {
		t.Fatalf("managed apply published an unauthenticated bundle: %v", err)
	}
	if _, found, err := j.ManagedBundle(bundle.InstanceID); found || err != nil {
		t.Fatalf("tampered pending ownership was visible = %t, error = %v", found, err)
	}
	if err := j.Finish(entry.ID, Interrupted); err != nil {
		t.Fatal(err)
	}
	entry = stageManagedTestBundle(t, j, nil, bundle)
	if err := j.Finish(entry.ID, Committed); err != nil {
		t.Fatal(err)
	}
	if _, err := j.db.Exec("UPDATE managed_bundles SET proof = '' WHERE instance_id = ?", bundle.InstanceID); err != nil {
		t.Fatal(err)
	}
	if _, found, err := j.ManagedBundle(bundle.InstanceID); found || err == nil || !strings.Contains(err.Error(), "invalid managed bundle record") {
		t.Fatalf("tampered live ownership was accepted = %t, error = %v", found, err)
	}
}

func TestManagedOwnershipCannotBeHiddenByChangingComposeColumn(t *testing.T) {
	j := openManagedTestJournal(t, testRoot(t), true)
	bundle := managedTestBundle(j, "bundle.yaml", "compose.yaml", "dev", "db", "v1", "data")
	entry := stageManagedTestBundle(t, j, nil, bundle)
	if err := j.Finish(entry.ID, Committed); err != nil {
		t.Fatal(err)
	}
	if _, err := j.db.Exec("UPDATE managed_bundles SET compose = 'other.yaml'"); err != nil {
		t.Fatal(err)
	}
	if _, err := j.ManagedBundles(bundle.Compose); err == nil {
		t.Error("tampering hid the original ownership from the planner")
	}
	next := managedTestBundle(j, "different.yaml", bundle.Compose, "dev", "db", "v2", "data")
	if err := j.BeginManaged(&Entry{Operation: BundleApply, Target: bundle.Compose}, nil, next); err == nil {
		t.Error("another bundle claimed the hidden resource")
	}
}

func TestManagedOwnershipIsolatedAndRedacted(t *testing.T) {
	const source, compose, profile, path = "/private/source-token.yaml", "compose.yaml", "profile-token", "path-secret-token"
	const revision, content = "revision-secret-token", "YAML secret bytes and environment password=secret-token"
	root := testRoot(t)
	j := openManagedTestJournal(t, root, true)
	bundle := managedTestBundle(j, source, compose, profile, path, revision, content)
	entry := stageManagedTestBundle(t, j, nil, bundle)
	assertRedacted := func() {
		t.Helper()
		files, err := os.ReadDir(j.Directory)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			data, err := os.ReadFile(filepath.Join(j.Directory, file.Name()))
			if err != nil {
				t.Fatal(err)
			}
			for _, secret := range []string{source, profile, path, revision, "secret-token", content} {
				if bytes.Contains(data, []byte(secret)) {
					t.Fatalf("journal file %s contains secret fixture data", file.Name())
				}
			}
		}
	}
	assertRedacted()
	if err := j.Finish(entry.ID, Committed); err != nil {
		t.Fatal(err)
	}
	assertRedacted()
	otherProfile := managedTestBundle(j, source, compose, "other", path, revision, content)
	if otherProfile.BundleID != bundle.BundleID || otherProfile.InstanceID == bundle.InstanceID {
		t.Fatal("profile selection lost bundle identity or reused instance identity")
	}
	if _, found, err := j.ManagedBundle(otherProfile.InstanceID); found || err != nil {
		t.Fatalf("new profile inherited ownership = %t, error = %v", found, err)
	}
	conflict := Entry{Operation: BundleApply, Target: compose}
	if err := j.BeginManaged(&conflict, nil, otherProfile); err == nil || !strings.Contains(err.Error(), "managed by another selection") {
		t.Fatalf("another profile claimed the same live resource: %v", err)
	}
	for _, other := range []ManagedBundle{
		managedTestBundle(j, "renamed.yaml", compose, profile, path, revision, content),
		managedTestBundle(j, source, "other.yaml", profile, path, revision, content),
	} {
		if other.InstanceID == bundle.InstanceID {
			t.Fatal("source or Compose target change reused the instance identity")
		}
		if _, found, err := j.ManagedBundle(other.InstanceID); found || err != nil {
			t.Fatalf("different selection inherited ownership = %t, error = %v", found, err)
		}
	}

	clonedRoot, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clonedRoot.Close() })
	if err := root.WriteFile(compose, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := clonedRoot.WriteFile(compose, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cloned := openManagedTestJournal(t, clonedRoot, true)
	clonedBundle := managedTestBundle(cloned, source, compose, profile, path, revision, content)
	if cloned.Directory == j.Directory || clonedBundle.BundleID == bundle.BundleID || clonedBundle.InstanceID == bundle.InstanceID ||
		clonedBundle.Resources[0].Fingerprint == bundle.Resources[0].Fingerprint {
		t.Fatal("copied project shares original ownership or proofs")
	}
	if owners, err := cloned.ManagedBundles(compose); len(owners) != 0 || err != nil {
		t.Fatalf("copied project inherited owners = %+v, error = %v", owners, err)
	}
}
