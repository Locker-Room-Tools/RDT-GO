// Package teamcatalog manages the CLI's explicitly registered preset sources.
package teamcatalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rdt/internal/preset"
)

// Entry associates a namespace with a local catalog directory.
type Entry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Remote *Pin   `json:"remote,omitempty"`
}

// ValidName reports whether name is an available namespace form.
func ValidName(name string) bool {
	return name != "builtin" && preset.ValidInstanceName(name) && filepath.IsLocal(name)
}

// Directory returns the user configuration directory for catalog entries.
func Directory() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate catalog registry: %w", err)
	}
	return filepath.Join(dir, "rdt", "catalogs"), nil
}

// AddLocal validates a local catalog and records its absolute directory.
func AddLocal(name, dir string) (Entry, error) {
	if !ValidName(name) {
		return Entry{}, invalidName(name)
	}
	if dir == "" {
		return Entry{}, errors.New("catalog directory is required")
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return Entry{}, fmt.Errorf("resolve catalog directory: %w", err)
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return Entry{}, fmt.Errorf("resolve catalog directory: %w", err)
	}
	if _, err := preset.ValidateCatalog(canonical); err != nil {
		return Entry{}, err
	}
	entry := Entry{Name: name, Path: canonical}
	if err := register(context.Background(), entry); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// Get returns an entry by its registered namespace.
func Get(name string) (Entry, error) {
	if !ValidName(name) {
		return Entry{}, invalidName(name)
	}
	dir, err := Directory()
	if err != nil {
		return Entry{}, err
	}
	entry, err := readEntry(dir, name)
	if errors.Is(err, os.ErrNotExist) {
		return Entry{}, missingRegistration(name)
	}
	return entry, err
}

// Remove deletes a catalog registration while holding its update lock.
func Remove(ctx context.Context, name string) error {
	if !ValidName(name) {
		return invalidName(name)
	}
	dir, err := Directory()
	if err != nil {
		return err
	}
	unlock, err := lockCatalog(ctx, dir, name)
	if errors.Is(err, os.ErrNotExist) {
		return missingRegistration(name)
	}
	if err != nil {
		return err
	}
	defer unlock()

	path := filepath.Join(dir, name+".json")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return missingRegistration(name)
	}
	if err != nil {
		return fmt.Errorf("inspect catalog registration %q: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("catalog registration %q must be a regular file", name)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove catalog registration %q: %w", name, err)
	}
	return nil
}

func missingRegistration(name string) error {
	return fmt.Errorf("catalog %q is not registered (see rdt catalog list)", name)
}

// List returns registered entries sorted by name and reports unreadable entries.
func List() ([]Entry, error) {
	dir, err := Directory()
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Entry{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read catalog registry: %w", err)
	}
	entries := make([]Entry, 0, len(files))
	var readErr error
	for _, file := range files {
		name, ok := strings.CutSuffix(file.Name(), ".json")
		if !ok || !ValidName(name) {
			continue
		}
		entry, err := readEntry(dir, name)
		if err != nil {
			readErr = errors.Join(readErr, err)
			continue
		}
		entries = append(entries, entry)
	}
	return entries, readErr
}

func invalidName(name string) error {
	return fmt.Errorf("invalid catalog name %q (use a lowercase name starting with a letter, up to 63 characters, excluding builtin)", name)
}

func readEntry(dir, name string) (Entry, error) {
	path := filepath.Join(dir, name+".json")
	info, err := os.Lstat(path)
	if err != nil {
		return Entry{}, fmt.Errorf("read catalog registration %q: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return Entry{}, fmt.Errorf("catalog registration %q must be a regular file", name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Entry{}, fmt.Errorf("read catalog registration %q: %w", name, err)
	}
	var entry Entry
	if json.Unmarshal(data, &entry) != nil || entry.Name != name ||
		!filepath.IsAbs(entry.Path) || filepath.Clean(entry.Path) != entry.Path {
		return Entry{}, fmt.Errorf("invalid catalog registration %q", name)
	}
	if entry.Remote != nil {
		if _, err := entry.Remote.archiveURL(); err != nil ||
			entry.Path != filepath.Join(snapshotPath(dir, entry.Remote.SHA256), presetDirectory) {
			return Entry{}, fmt.Errorf("invalid remote catalog registration %q", name)
		}
	}
	return entry, nil
}

func register(ctx context.Context, entry Entry) error {
	dir, err := Directory()
	if err != nil {
		return err
	}
	staged, err := stageEntry(dir, entry)
	if err != nil {
		return err
	}
	defer os.Remove(staged)
	unlock, err := lockCatalog(ctx, dir, entry.Name)
	if err != nil {
		return err
	}
	defer unlock()
	// Link publishes the complete entry and fails if the name was registered concurrently.
	err = os.Link(staged, filepath.Join(dir, entry.Name+".json"))
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("catalog %q is already registered (see rdt catalog list)", entry.Name)
	}
	if err != nil {
		return fmt.Errorf("register catalog %q: %w", entry.Name, err)
	}
	return nil
}

func stageEntry(dir string, entry Entry) (string, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create catalog registry: %w", err)
	}
	file, err := os.CreateTemp(dir, ".catalog-*")
	if err != nil {
		return "", fmt.Errorf("stage catalog registration: %w", err)
	}
	writeErr := json.NewEncoder(file).Encode(entry)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = os.Remove(file.Name())
		return "", fmt.Errorf("write catalog registration: %w", err)
	}
	return file.Name(), nil
}
