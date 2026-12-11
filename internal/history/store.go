// Package history stores the local metadata journal for a Compose project.
package history

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"

	_ "modernc.org/sqlite"
)

const schemaVersion = 1

const schema = `
CREATE TABLE operations (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at TEXT NOT NULL,
	operation TEXT NOT NULL,
	target TEXT NOT NULL,
	files INTEGER NOT NULL,
	status TEXT NOT NULL CHECK (status IN ('pending', 'committed', 'interrupted')),
	before BLOB,
	after BLOB,
	publication BLOB,
	inverse TEXT,
	proof BLOB NOT NULL
) STRICT;
PRAGMA user_version = 1;
`

type Journal struct {
	Directory string
	db        *sql.DB
	keyFile   *os.File
	key       []byte
}

// Open locates the journal for the physical project directory. A read of an
// empty project returns a journal with no database and creates no files.
func Open(root *os.Root, create bool) (_ *Journal, err error) {
	project, err := filepath.Abs(root.Name())
	if err != nil {
		return nil, err
	}
	project, err = filepath.EvalSymlinks(project)
	if err != nil {
		return nil, err
	}
	current, err := os.Stat(project)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(opened, current) {
		return nil, errors.New("the Compose project directory changed")
	}
	state, err := stateDirectory()
	if err != nil {
		return nil, err
	}
	id := sha256.Sum256([]byte(project))
	parent := filepath.Join(state, "rdt", "history")
	j := &Journal{Directory: filepath.Join(parent, hex.EncodeToString(id[:]))}
	dbPath := filepath.Join(j.Directory, "history.sqlite3")
	if !create {
		if _, err := os.Lstat(dbPath); errors.Is(err, os.ErrNotExist) {
			return j, nil
		} else if err != nil {
			return nil, err
		}
	} else if err := os.MkdirAll(j.Directory, 0o700); err != nil {
		return nil, err
	}
	for _, dir := range []string{filepath.Dir(parent), parent, j.Directory} {
		info, err := os.Lstat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
			return nil, errors.New("history directories must be private and cannot be symlinks")
		}
	}
	file, err := openPrivate(dbPath, create)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	path := filepath.ToSlash(dbPath)
	if path[0] != '/' {
		path = "/" + path
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=busy_timeout(5000)&_pragma=synchronous(FULL)&_txlock=immediate"}
	j.db, err = sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = j.Close()
		}
	}()
	j.db.SetMaxOpenConns(1)
	if err := j.migrate(); err != nil {
		return nil, err
	}
	return j, nil
}

func (j *Journal) Close() error {
	var err error
	if j.keyFile != nil {
		err = j.keyFile.Close()
	}
	if j.db != nil {
		err = errors.Join(err, j.db.Close())
	}
	return err
}

func stateDirectory() (string, error) {
	if value := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(value) {
		return value, nil
	}
	switch runtime.GOOS {
	case "windows":
		if value := os.Getenv("LOCALAPPDATA"); filepath.IsAbs(value) {
			return value, nil
		}
		return os.UserConfigDir()
	case "darwin":
		return os.UserConfigDir()
	default:
		home, err := os.UserHomeDir()
		return filepath.Join(home, ".local", "state"), err
	}
}

func openPrivate(path string, create bool) (*os.File, error) {
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
			return nil, errors.New("history files must be private regular files")
		}
	} else if !create || !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	flags := os.O_RDWR
	if create {
		flags |= os.O_CREATE
	}
	return os.OpenFile(path, flags, 0o600)
}

func (j *Journal) migrate() error {
	tx, err := j.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version != 0 && version != schemaVersion {
		return fmt.Errorf("unsupported history schema version %d", version)
	}
	keyPath := filepath.Join(j.Directory, "fingerprint.key")
	j.keyFile, err = openPrivate(keyPath, version == 0)
	if err != nil {
		return err
	}
	j.key = make([]byte, sha256.Size)
	info, err := j.keyFile.Stat()
	if err != nil {
		return err
	}
	if version == 0 && info.Size() == 0 {
		rand.Read(j.key)
		if _, err := j.keyFile.WriteAt(j.key, 0); err != nil {
			return err
		}
		if err := j.keyFile.Sync(); err != nil {
			return err
		}
	} else {
		if info.Size() != int64(len(j.key)) {
			return errors.New("invalid history fingerprint key")
		}
		if _, err := j.keyFile.ReadAt(j.key, 0); err != nil {
			return err
		}
	}
	if version == 0 {
		if _, err := tx.Exec(schema); err != nil {
			return err
		}
	}
	return tx.Commit()
}
