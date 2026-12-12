package teamcatalog

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"rdt/internal/preset"
)

// Resolve finds the preset key and directory for a CLI selection.
// Unqualified IDs retain the caller's existing catalog.
func Resolve(id, dir string) (string, string, error) {
	name, key, qualified := strings.Cut(id, "/")
	if !qualified {
		return id, dir, nil
	}
	if !ValidName(name) || !preset.ValidID(key) {
		return "", "", fmt.Errorf("invalid namespaced preset %q (expected catalog/preset)", id)
	}
	if dir != "" {
		return "", "", fmt.Errorf("namespaced preset %q cannot be used with --preset-dir", id)
	}
	entry, err := Get(name)
	if err != nil {
		return "", "", err
	}
	path, err := entry.sourcePath()
	if err != nil {
		return "", "", err
	}
	return key, path, nil
}

// PresetIDs returns the discoverable preset IDs for a CLI catalog.
// Stale registrations are skipped so they cannot hide healthy catalogs.
func PresetIDs(dir string) ([]string, error) {
	ids, err := preset.List(dir)
	if err != nil || dir != "" {
		return ids, err
	}
	entries, _ := List()
	for _, entry := range entries {
		path, err := entry.sourcePath()
		if err != nil {
			continue
		}
		keys, err := preset.List(path)
		if err != nil {
			continue
		}
		for _, key := range keys {
			ids = append(ids, entry.Name+"/"+key)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

func (entry Entry) sourcePath() (string, error) {
	if entry.Remote != nil {
		if err := checkSnapshot(filepath.Dir(entry.Path), *entry.Remote); err != nil {
			return "", fmt.Errorf("cannot verify cached catalog %q: %w", entry.Name, err)
		}
		return entry.Path, nil
	}
	path, err := filepath.EvalSymlinks(entry.Path)
	if err != nil || path != entry.Path {
		return "", fmt.Errorf("catalog %q source is unavailable or has moved (see rdt catalog list)", entry.Name)
	}
	return path, nil
}
