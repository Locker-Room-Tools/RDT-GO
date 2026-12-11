package history

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

type Operation string

const (
	Add         Operation = "add"
	Batch       Operation = "add_batch"
	Remove      Operation = "remove"
	Override    Operation = "compose_override"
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
// range restores a companion-free, insertion-only change without saved YAML.
type Range struct {
	Offset int `json:"offset"`
	Length int `json:"length"`
}

// Entry contains the operation metadata exposed by history. Fingerprints and
// inverse instructions stay private to the journal and its undo consumer.
type Entry struct {
	ID          int64     `json:"id"`
	Time        time.Time `json:"time"`
	Operation   Operation `json:"operation"`
	Target      string    `json:"target"`
	FileCount   int       `json:"file_count"`
	Status      Status    `json:"status"`
	Reversible  bool      `json:"reversible"`
	Before      []byte    `json:"-"`
	After       []byte    `json:"-"`
	Inverse     []Range   `json:"-"`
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
	}{e, e.Before, e.After, e.Inverse, e.publication})
	mac := hmac.New(sha256.New, j.key)
	mac.Write([]byte("entry\x00"))
	mac.Write(payload)
	return mac.Sum(nil)
}

func (j *Journal) Begin(e *Entry) error {
	e.Time = time.Now().UTC()
	var inverse any
	if e.Reversible {
		data, err := json.Marshal(e.Inverse)
		if err != nil {
			return err
		}
		inverse = string(data)
	}
	tx, err := j.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec(`INSERT INTO operations (at, operation, target, files, status, before, after, inverse, proof)
		VALUES (?, ?, ?, ?, 'pending', ?, ?, ?, X'')`, e.Time.Format(time.RFC3339Nano), e.Operation, e.Target, e.FileCount, e.Before, e.After, inverse)
	if err != nil {
		return err
	}
	e.ID, err = result.LastInsertId()
	if err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE operations SET proof = ? WHERE id = ?", j.proof(*e), e.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func (j *Journal) BindPublication(e Entry, file *os.File) error {
	proof, _, err := j.publicationProof(file)
	if err != nil {
		return err
	}
	e.publication = proof
	_, err = j.db.Exec("UPDATE operations SET publication = ?, proof = ? WHERE id = ? AND status = 'pending'",
		e.publication, j.proof(e), e.ID)
	return err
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
	if _, err := tx.Exec("UPDATE operations SET status = ? WHERE id = ? AND status = 'pending'", status, id); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM operations WHERE id IN (SELECT id FROM operations WHERE status != 'pending' ORDER BY id DESC LIMIT -1 OFFSET ?)", retain); err != nil {
		return err
	}
	return tx.Commit()
}

func (j *Journal) Abort(id int64) error {
	_, err := j.db.Exec("DELETE FROM operations WHERE id = ? AND status = 'pending'", id)
	return err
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
			e.Reversible = true
			if err := json.Unmarshal([]byte(*inverse), &e.Inverse); err != nil {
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
