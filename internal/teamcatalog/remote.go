package teamcatalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"rdt/internal/preset"
)

// AddRemote verifies a pinned catalog and registers its local snapshot.
func AddRemote(ctx context.Context, name string, pin Pin) (Entry, error) {
	return remoteCatalogs{client: http.DefaultClient}.add(ctx, name, pin)
}

// Update changes the active snapshot of a remote catalog. Empty revision and
// digest reuse its current pin. A previously verified snapshot needs no download.
func Update(ctx context.Context, name, revision, digest string) (Entry, error) {
	return remoteCatalogs{client: http.DefaultClient}.update(ctx, name, revision, digest)
}

type remoteCatalogs struct {
	client *http.Client
}

func (r remoteCatalogs) add(ctx context.Context, name string, pin Pin) (Entry, error) {
	if !ValidName(name) {
		return Entry{}, invalidName(name)
	}
	dir, err := Directory()
	if err != nil {
		return Entry{}, err
	}
	if _, err := os.Lstat(filepath.Join(dir, name+".json")); err == nil {
		return Entry{}, fmt.Errorf("catalog %q is already registered; see rdt catalog list", name)
	} else if !errors.Is(err, os.ErrNotExist) {
		return Entry{}, fmt.Errorf("inspect catalog registration %q: %w", name, err)
	}
	catalogPath, err := r.snapshot(ctx, dir, pin)
	if err != nil {
		return Entry{}, err
	}
	entry := Entry{Name: name, Path: catalogPath, Remote: &pin}
	if err := register(ctx, entry); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

func (r remoteCatalogs) update(ctx context.Context, name, revision, digest string) (Entry, error) {
	if !ValidName(name) {
		return Entry{}, invalidName(name)
	}
	dir, err := Directory()
	if err != nil {
		return Entry{}, err
	}
	entry, err := Get(name)
	if err != nil {
		return Entry{}, err
	}
	if entry.Remote == nil {
		return Entry{}, fmt.Errorf("catalog %q is local; update its source directory directly", name)
	}
	unlock, err := lockCatalog(ctx, dir, name)
	if err != nil {
		return Entry{}, err
	}
	defer unlock()
	entry, err = Get(name)
	if err != nil {
		return Entry{}, err
	}
	if entry.Remote == nil {
		return Entry{}, fmt.Errorf("catalog %q is local; update its source directory directly", name)
	}
	pin := *entry.Remote
	if revision != "" || digest != "" {
		pin.Revision, pin.SHA256 = revision, digest
	}
	catalogPath, err := r.snapshot(ctx, dir, pin)
	if err != nil {
		return Entry{}, err
	}
	if pin == *entry.Remote {
		return entry, nil
	}
	updated := Entry{Name: name, Path: catalogPath, Remote: &pin}
	staged, err := stageEntry(dir, updated)
	if err != nil {
		return Entry{}, err
	}
	defer os.Remove(staged)
	// Users can unregister a catalog by removing its file during the download.
	current, err := Get(name)
	if err != nil {
		return Entry{}, err
	}
	if current.Remote == nil || *current.Remote != *entry.Remote {
		return Entry{}, fmt.Errorf("catalog %q registration changed during update", name)
	}
	if err := os.Rename(staged, filepath.Join(dir, name+".json")); err != nil {
		return Entry{}, fmt.Errorf("activate catalog revision: %w", err)
	}
	return updated, nil
}

func snapshotPath(registryDir, digest string) string {
	return filepath.Join(filepath.Dir(registryDir), "catalog-cache", digest)
}

func (r remoteCatalogs) snapshot(ctx context.Context, dir string, pin Pin) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if _, err := pin.archiveURL(); err != nil {
		return "", err
	}
	target := snapshotPath(dir, pin.SHA256)
	presets := filepath.Join(target, presetDirectory)
	if err := checkSnapshot(target, pin); err == nil {
		if _, err := preset.ValidateCatalog(presets); err != nil {
			return "", fmt.Errorf("invalid cached catalog: %w", err)
		}
		return presets, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	archive, err := downloadArchive(ctx, r.client, pin)
	if err != nil {
		return "", err
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", fmt.Errorf("create catalog cache: %w", err)
	}
	stage, err := os.MkdirTemp(parent, ".catalog-*")
	if err != nil {
		return "", fmt.Errorf("create catalog staging directory: %w", err)
	}
	defer os.RemoveAll(stage)
	if err := extractArchive(stage, archive, pin.Revision); err != nil {
		return "", err
	}
	if _, err := preset.ValidateCatalog(filepath.Join(stage, presetDirectory)); err != nil {
		return "", fmt.Errorf("invalid downloaded catalog: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stage, snapshotArchive), archive, 0o600); err != nil {
		return "", fmt.Errorf("save verified catalog ZIP: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.Rename(stage, target); err != nil {
		// Concurrent registrations can stage the same digest. The winner's
		// nonempty snapshot stays in place and has the same verified contents.
		if cachedErr := checkSnapshot(target, pin); cachedErr != nil {
			return "", fmt.Errorf("publish catalog snapshot: %w", err)
		}
	}
	return presets, nil
}

func lockCatalog(ctx context.Context, dir, name string) (func(), error) {
	file, err := os.OpenFile(filepath.Join(dir, "."+name+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open catalog update lock: %w", err)
	}
	wait, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		locked, err := tryCatalogLock(file)
		if err != nil {
			file.Close()
			return nil, fmt.Errorf("lock catalog update: %w", err)
		}
		if locked {
			return func() {
				unlockCatalogFile(file)
				file.Close()
			}, nil
		}
		select {
		case <-wait.Done():
			file.Close()
			return nil, fmt.Errorf("waiting for catalog update: %w", wait.Err())
		case <-ticker.C:
		}
	}
}
