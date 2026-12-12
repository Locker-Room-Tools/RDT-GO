package history

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Operation string

const (
	Add         Operation = "add"
	Batch       Operation = "add_batch"
	BundleApply Operation = "bundle_apply"
	Remove      Operation = "remove"
	Override    Operation = "compose_override"
	ImageDigest Operation = "compose_image_digest"
	Environment Operation = "compose_env"
	Undo        Operation = "undo"
)

type Status string

const (
	Pending     Status = "pending"
	Committed   Status = "committed"
	Interrupted Status = "interrupted"
)

const retain = 100

// Range describes bytes added to the published Compose file. Removing every
// range restores an insertion-only change without saved YAML.
type Range struct {
	Offset int `json:"offset"`
	Length int `json:"length"`
}

// Companion records only the path and proofs of the file published by RDT.
type Companion struct {
	Path        string      `json:"path"`
	Fingerprint []byte      `json:"fingerprint"`
	Publication []byte      `json:"publication"`
	Mode        os.FileMode `json:"mode"`
}

type CompanionSet struct {
	Base  string      `json:"base,omitempty"`
	Files []Companion `json:"files"`
}

type inverseRecord struct {
	Version    int           `json:"version"`
	Reversible bool          `json:"reversible"`
	Ranges     []Range       `json:"ranges"`
	Companions *CompanionSet `json:"companions"`
}

// Entry contains the operation metadata exposed by history. Fingerprints and
// inverse instructions stay private to the journal and its undo consumer.
type Entry struct {
	ID          int64         `json:"id"`
	Time        time.Time     `json:"time"`
	Operation   Operation     `json:"operation"`
	Target      string        `json:"target"`
	FileCount   int           `json:"file_count"`
	Status      Status        `json:"status"`
	Reversible  bool          `json:"reversible"`
	Before      []byte        `json:"-"`
	After       []byte        `json:"-"`
	Inverse     []Range       `json:"-"`
	Companions  *CompanionSet `json:"-"`
	publication []byte
}

// Fingerprint authenticates the whole file and its name. A missing file has
// no fingerprint. The key is kept outside SQLite and its transaction files.
func (j *Journal) Fingerprint(name string, data []byte, exists bool) []byte {
	if !exists {
		return nil
	}
	mac := hmac.New(sha256.New, j.key)
	mac.Write([]byte("file\x00" + name + "\x00"))
	mac.Write(data)
	return mac.Sum(nil)
}

func (j *Journal) proof(e Entry) []byte {
	// Status changes during recovery. The operation and inverse data are immutable.
	e.Status = ""
	payload, _ := json.Marshal(struct {
		Entry
		Before      []byte
		After       []byte
		Inverse     []Range
		Publication []byte
		Companions  *CompanionSet `json:",omitempty"`
	}{e, e.Before, e.After, e.Inverse, e.publication, e.Companions})
	mac := hmac.New(sha256.New, j.key)
	mac.Write([]byte("entry\x00"))
	mac.Write(payload)
	return mac.Sum(nil)
}

// SameOperation compares all authenticated operation and publication metadata.
func (j *Journal) SameOperation(a, b Entry) bool {
	return hmac.Equal(j.proof(a), j.proof(b))
}

func (e Entry) encodeInverse() (any, error) {
	var value any
	switch {
	case e.Companions != nil:
		value = inverseRecord{1, e.Reversible, e.Inverse, e.Companions}
	case e.Reversible:
		value = e.Inverse
	default:
		return nil, nil
	}
	data, err := json.Marshal(value)
	return string(data), err
}

func (e *Entry) decodeInverse(data string) error {
	if len(data) != 0 && data[0] == '{' {
		var record inverseRecord
		if err := json.Unmarshal([]byte(data), &record); err != nil || record.Version != 1 || record.Companions == nil {
			return errors.New("invalid history companion manifest")
		}
		e.Reversible, e.Inverse, e.Companions = record.Reversible, record.Ranges, record.Companions
		return nil
	}
	e.Reversible = true
	return json.Unmarshal([]byte(data), &e.Inverse)
}

func (j *Journal) Begin(e *Entry) error {
	if e.Operation == BundleApply {
		return errors.New("managed bundle apply requires an ownership baseline")
	}
	tx, err := j.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := j.insertEntry(tx, e); err != nil {
		return err
	}
	return tx.Commit()
}

func (j *Journal) insertEntry(tx *sql.Tx, e *Entry) error {
	e.Time = time.Now().UTC()
	inverse, err := e.encodeInverse()
	if err != nil {
		return err
	}
	if e.Companions != nil {
		// Commit the format change with the first compound row so an older
		// reader fails at open before attempting to decode the new inverse.
		var version int
		if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		if !supportedSchema(version) {
			return fmt.Errorf("unsupported history schema version %d", version)
		}
		if version == singleFileSchemaVersion {
			if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", companionSchemaVersion)); err != nil {
				return err
			}
		}
	}
	result, err := tx.Exec(`INSERT INTO operations (at, operation, target, files, status, before, after, inverse, proof)
		VALUES (?, ?, ?, ?, 'pending', ?, ?, ?, X'')`, e.Time.Format(time.RFC3339Nano), e.Operation, e.Target, e.FileCount, e.Before, e.After, inverse)
	if err != nil {
		return err
	}
	e.ID, err = result.LastInsertId()
	if err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE operations SET proof = ? WHERE id = ?", j.proof(*e), e.ID)
	return err
}

func (j *Journal) BindPublication(e Entry, file *os.File) error {
	proof, links, err := j.publicationProof(file)
	if err != nil {
		return err
	}
	if e.Operation == BundleApply && links != 1 {
		return errors.New("the new managed Compose file does not have a single link")
	}
	e.publication = proof
	inverse, err := e.encodeInverse()
	if err != nil {
		return err
	}
	_, err = j.db.Exec("UPDATE operations SET publication = ?, inverse = ?, proof = ? WHERE id = ? AND status = 'pending'",
		e.publication, inverse, j.proof(e), e.ID)
	return err
}

func (j *Journal) BindCompanion(c *Companion, file *os.File) error {
	proof, links, err := j.publicationProof(file)
	if err != nil {
		return err
	}
	if links != 1 {
		return errors.New("the new companion does not have a single link")
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	c.Publication, c.Mode = proof, info.Mode()
	return nil
}

func (j *Journal) CompanionMatches(c Companion, data []byte, file *os.File) (bool, error) {
	if !hmac.Equal(c.Fingerprint, j.Fingerprint(c.Path, data, true)) {
		return false, nil
	}
	proof, links, err := j.publicationProof(file)
	if err != nil || links != 1 || !hmac.Equal(c.Publication, proof) {
		return false, err
	}
	info, err := file.Stat()
	return err == nil && info.Mode() == c.Mode, err
}

func (j *Journal) PublicationMatches(e Entry, file *os.File) (bool, uint64, error) {
	proof, links, err := j.publicationProof(file)
	return err == nil && hmac.Equal(e.publication, proof), links, err
}

func (j *Journal) publicationProof(file *os.File) ([]byte, uint64, error) {
	identity, links, err := fileIdentity(file)
	if err != nil {
		return nil, 0, err
	}
	mac := hmac.New(sha256.New, j.key)
	mac.Write([]byte("publication\x00" + identity))
	return mac.Sum(nil), links, nil
}

// Finish marks successful publication or a crash whose result cannot be proven.
func (j *Journal) Finish(id int64, status Status) error {
	tx, err := j.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := j.finishManaged(tx, id, status); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE operations SET status = ? WHERE id = ? AND status = 'pending'", status, id); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM operations WHERE id IN (SELECT id FROM operations WHERE status != 'pending' ORDER BY id DESC LIMIT -1 OFFSET ?)", retain); err != nil {
		return err
	}
	return tx.Commit()
}

func (j *Journal) Abort(id int64) error {
	tx, err := j.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := j.finishManaged(tx, id, Interrupted); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM operations WHERE id = ? AND status = 'pending'", id); err != nil {
		return err
	}
	return tx.Commit()
}

func (j *Journal) Entries() ([]Entry, error) {
	list := make([]Entry, 0)
	if j.db == nil {
		return list, nil
	}
	rows, err := j.db.Query("SELECT id, at, operation, target, files, status, before, after, publication, inverse, proof FROM operations ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e Entry
		var at string
		var inverse *string
		var proof []byte
		if err := rows.Scan(&e.ID, &at, &e.Operation, &e.Target, &e.FileCount, &e.Status, &e.Before, &e.After, &e.publication, &inverse, &proof); err != nil {
			return nil, err
		}
		e.Time, err = time.Parse(time.RFC3339Nano, at)
		if err != nil {
			return nil, err
		}
		if inverse != nil {
			if err := e.decodeInverse(*inverse); err != nil {
				return nil, errors.New("invalid history inverse")
			}
		}
		if !filepath.IsLocal(e.Target) || filepath.Base(e.Target) != e.Target || e.Target == "." || !hmac.Equal(proof, j.proof(e)) {
			return nil, errors.New("invalid history record")
		}
		list = append(list, e)
	}
	return list, rows.Err()
}
