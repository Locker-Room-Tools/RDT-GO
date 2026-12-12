package history

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
)

const managedSchema = `
CREATE TABLE managed_bundles (
	instance_id TEXT PRIMARY KEY,
	compose TEXT NOT NULL,
	payload BLOB NOT NULL,
	proof TEXT NOT NULL
) STRICT;
CREATE TABLE managed_pending (
	operation_id INTEGER PRIMARY KEY,
	instance_id TEXT NOT NULL UNIQUE,
	compose TEXT NOT NULL,
	payload BLOB NOT NULL,
	proof TEXT NOT NULL
) STRICT;
PRAGMA user_version = 3;
`

// ManagedBundle is the published ownership baseline of one bundle selection.
// Only Compose is a literal path. The identity and source metadata are keyed digests.
type ManagedBundle struct {
	BundleID   string            `json:"bundle_id"`
	InstanceID string            `json:"instance_id"`
	Compose    string            `json:"compose"`
	Revision   string            `json:"revision,omitempty"`
	Integrity  string            `json:"integrity,omitempty"`
	Resources  []ManagedResource `json:"resources"`
}

// ManagedResource identifies an output without exposing its name or contents.
type ManagedResource struct {
	InstanceID  string `json:"instance_id"`
	Kind        string `json:"kind"`
	Path        string `json:"path"`
	Revision    string `json:"revision,omitempty"`
	Integrity   string `json:"integrity,omitempty"`
	Fingerprint string `json:"fingerprint"`
}

// ManagedIdentity scopes a source to this project, then selects its target and profile.
func (j *Journal) ManagedIdentity(source, compose, profile string) (bundleID, instanceID string) {
	bundleID = j.managedDigest("bundle", source)
	return bundleID, j.managedDigest("instance", bundleID, compose, profile)
}

func (j *Journal) ManagedInstance(instanceID, binding string) string {
	return j.managedDigest("binding", instanceID, binding)
}

func (j *Journal) ManagedResourcePath(compose, kind, path string) string {
	return j.managedDigest("path", compose, kind, path)
}

func (j *Journal) ManagedFingerprint(compose, kind, path string, data []byte) string {
	return j.managedDigest("resource", compose, kind, path, string(data))
}

func (j *Journal) ManagedRevision(revision string) string {
	if revision == "" {
		return ""
	}
	return j.managedDigest("revision", revision)
}

func (j *Journal) ManagedIntegrity(integrity string) string {
	if integrity == "" {
		return ""
	}
	return j.managedDigest("integrity", integrity)
}

func (j *Journal) managedDigest(domain string, parts ...string) string {
	if len(j.key) == 0 {
		return ""
	}
	mac := hmac.New(sha256.New, j.key)
	mac.Write([]byte("managed\x00" + domain + "\x00"))
	for _, part := range parts {
		fmt.Fprintf(mac, "%d:", len(part))
		mac.Write([]byte(part))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func (j *Journal) ManagedBundle(instanceID string) (ManagedBundle, bool, error) {
	if j.db == nil {
		return ManagedBundle{}, false, nil
	}
	version, err := readManagedSchema(j.db)
	if err != nil || version != managedSchemaVersion {
		return ManagedBundle{}, false, err
	}
	return j.readManagedBundle(j.db, instanceID)
}

func (j *Journal) ManagedBundles(compose string) ([]ManagedBundle, error) {
	if j.db == nil {
		return nil, nil
	}
	version, err := readManagedSchema(j.db)
	if err != nil || version != managedSchemaVersion {
		return nil, err
	}
	return j.readManagedBundles(j.db, compose)
}

// BeginManaged authenticates and stages ownership alongside a pending operation.
// A nil baseline asserts that the instance has never been managed in this project.
func (j *Journal) BeginManaged(e *Entry, baseline *ManagedBundle, bundle ManagedBundle) error {
	if e.Operation != BundleApply || e.Reversible || len(e.Inverse) != 0 || bundle.Compose != e.Target || j.db == nil {
		return errors.New("invalid managed bundle operation")
	}
	bundle, err := normalizeManagedBundle(bundle)
	if err != nil {
		return err
	}
	if baseline != nil {
		normalized, err := normalizeManagedBundle(*baseline)
		if err != nil {
			return err
		}
		baseline = &normalized
	}
	tx, err := j.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	version, err := readManagedSchema(tx)
	if err != nil {
		return err
	}
	if version != managedSchemaVersion {
		if _, err := tx.Exec(managedSchema); err != nil {
			return err
		}
	}
	current, exists, err := j.readManagedBundle(tx, bundle.InstanceID)
	if err != nil {
		return err
	}
	if exists != (baseline != nil) || exists && (!equalManagedBundle(current, *baseline) || current.BundleID != bundle.BundleID || current.Compose != bundle.Compose) {
		return errors.New("managed bundle ownership changed during planning")
	}
	if err := j.checkManagedConflicts(tx, bundle); err != nil {
		return err
	}
	staged := *e
	if err := j.insertEntry(tx, &staged); err != nil {
		return err
	}
	payload, err := json.Marshal(bundle)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO managed_pending (operation_id, instance_id, compose, payload, proof) VALUES (?, ?, ?, ?, ?)`,
		staged.ID, bundle.InstanceID, bundle.Compose, payload, j.managedDigest("pending", strconv.FormatInt(staged.ID, 10), string(payload))); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	*e = staged
	return nil
}

type managedQuery interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func readManagedSchema(q managedQuery) (int, error) {
	var version int
	if err := q.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return 0, err
	}
	if !supportedSchema(version) {
		return 0, fmt.Errorf("unsupported history schema version %d", version)
	}
	return version, nil
}

func (j *Journal) readManagedBundle(q managedQuery, instanceID string) (ManagedBundle, bool, error) {
	var compose, proof string
	var payload []byte
	err := q.QueryRow("SELECT compose, payload, proof FROM managed_bundles WHERE instance_id = ?", instanceID).Scan(&compose, &payload, &proof)
	if errors.Is(err, sql.ErrNoRows) {
		return ManagedBundle{}, false, nil
	}
	if err != nil {
		return ManagedBundle{}, false, err
	}
	bundle, err := j.decodeManagedBundle("bundle record", "", instanceID, compose, payload, proof)
	return bundle, err == nil, err
}

func (j *Journal) readManagedBundles(q managedQuery, compose string) ([]ManagedBundle, error) {
	// Authenticate the routing columns before filtering. A changed filename
	// must never make an existing ownership claim disappear from a plan.
	rows, err := q.Query("SELECT instance_id, compose, payload, proof FROM managed_bundles ORDER BY instance_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var bundles []ManagedBundle
	for rows.Next() {
		var instanceID, target, proof string
		var payload []byte
		if err := rows.Scan(&instanceID, &target, &payload, &proof); err != nil {
			return nil, err
		}
		bundle, err := j.decodeManagedBundle("bundle record", "", instanceID, target, payload, proof)
		if err != nil {
			return nil, err
		}
		if bundle.Compose == compose {
			bundles = append(bundles, bundle)
		}
	}
	return bundles, rows.Err()
}

func (j *Journal) checkManagedConflicts(tx *sql.Tx, bundle ManagedBundle) error {
	var pending bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM managed_pending)").Scan(&pending); err != nil {
		return err
	}
	if pending {
		return errors.New("managed bundle apply is already pending for this project")
	}
	others, err := j.readManagedBundles(tx, bundle.Compose)
	if err != nil {
		return err
	}
	paths := make(map[[2]string]struct{}, len(bundle.Resources))
	for _, resource := range bundle.Resources {
		paths[[2]string{resource.Kind, resource.Path}] = struct{}{}
	}
	for _, other := range others {
		if other.InstanceID == bundle.InstanceID {
			continue
		}
		for _, resource := range other.Resources {
			if _, found := paths[[2]string{resource.Kind, resource.Path}]; found {
				return errors.New("bundle resource is already managed by another selection")
			}
		}
	}
	return nil
}

func (j *Journal) finishManaged(tx *sql.Tx, id int64, status Status) error {
	var operation Operation
	err := tx.QueryRow("SELECT operation FROM operations WHERE id = ? AND status = 'pending'", id).Scan(&operation)
	if errors.Is(err, sql.ErrNoRows) || err == nil && operation != BundleApply {
		return nil
	}
	if err != nil {
		return err
	}
	if status != Committed && status != Interrupted {
		return errors.New("managed bundle apply requires a terminal status")
	}
	if status == Committed {
		var instanceID, compose, proof string
		var payload []byte
		if err := tx.QueryRow("SELECT instance_id, compose, payload, proof FROM managed_pending WHERE operation_id = ?", id).Scan(&instanceID, &compose, &payload, &proof); err != nil {
			return err
		}
		if _, err := j.decodeManagedBundle("pending", strconv.FormatInt(id, 10), instanceID, compose, payload, proof); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO managed_bundles (instance_id, compose, payload, proof) VALUES (?, ?, ?, ?)
			ON CONFLICT(instance_id) DO UPDATE SET payload = excluded.payload, proof = excluded.proof`,
			instanceID, compose, payload, j.managedDigest("bundle record", "", string(payload))); err != nil {
			return err
		}
	}
	_, err = tx.Exec("DELETE FROM managed_pending WHERE operation_id = ?", id)
	return err
}

func (j *Journal) decodeManagedBundle(domain, id, instanceID, compose string, payload []byte, proof string) (ManagedBundle, error) {
	var bundle ManagedBundle
	if !hmac.Equal([]byte(proof), []byte(j.managedDigest(domain, id, string(payload)))) ||
		json.Unmarshal(payload, &bundle) != nil || bundle.InstanceID != instanceID || bundle.Compose != compose {
		return ManagedBundle{}, errors.New("invalid managed bundle record")
	}
	return normalizeManagedBundle(bundle)
}

func normalizeManagedBundle(bundle ManagedBundle) (ManagedBundle, error) {
	if !validManagedDigest(bundle.BundleID) || !validManagedDigest(bundle.InstanceID) ||
		!filepath.IsLocal(bundle.Compose) || filepath.Base(bundle.Compose) != bundle.Compose || bundle.Compose == "." ||
		!validManagedSource(bundle.Revision, bundle.Integrity) {
		return ManagedBundle{}, errors.New("invalid managed bundle identity or source metadata")
	}
	bundle.Resources = slices.Clone(bundle.Resources)
	slices.SortFunc(bundle.Resources, func(a, b ManagedResource) int {
		if order := cmp.Compare(a.Kind, b.Kind); order != 0 {
			return order
		}
		return cmp.Compare(a.Path, b.Path)
	})
	for i, resource := range bundle.Resources {
		if !validManagedKind(resource.Kind) || !validManagedDigest(resource.Path) || !validManagedDigest(resource.InstanceID) ||
			!validManagedDigest(resource.Fingerprint) || !validManagedSource(resource.Revision, resource.Integrity) {
			return ManagedBundle{}, errors.New("invalid managed bundle resource")
		}
		if i > 0 && resource.Kind == bundle.Resources[i-1].Kind && resource.Path == bundle.Resources[i-1].Path {
			return ManagedBundle{}, errors.New("duplicate managed bundle resource")
		}
	}
	return bundle, nil
}

func validManagedKind(kind string) bool {
	switch kind {
	case "service", "network", "volume", "config", "secret", "file":
		return true
	}
	return false
}

func validManagedSource(revision, integrity string) bool {
	return (revision == "" || validManagedDigest(revision)) && (integrity == "" || validManagedDigest(integrity))
}

func validManagedDigest(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func equalManagedBundle(a, b ManagedBundle) bool {
	return a.BundleID == b.BundleID && a.InstanceID == b.InstanceID && a.Compose == b.Compose &&
		a.Revision == b.Revision && a.Integrity == b.Integrity && slices.Equal(a.Resources, b.Resources)
}
