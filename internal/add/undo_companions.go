package add

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rdt/internal/history"
	"rdt/internal/preset"
)

const undoCompanionDir = lockName + "/companions"

func companionName(path string) (string, bool) {
	name, err := filepath.Localize(path)
	parts := strings.Split(strings.ToLower(path), "/")
	base := parts[len(parts)-1]
	safe := err == nil && name != "." && !strings.ContainsAny(path, `:\`) &&
		parts[0] != strings.ToLower(lockName) && parts[0] != strings.ToLower(cleanupRecordsDir) && parts[0] != ".git" &&
		base != ".env" && !strings.HasPrefix(base, ".env.") && !strings.HasSuffix(base, ".env")
	return name, safe
}

func companionManifest(j *history.Journal, base *composeSnapshot, files []preset.File) *history.CompanionSet {
	set := &history.CompanionSet{Files: make([]history.Companion, 0, len(files))}
	if base != nil {
		set.Base = base.name
	}
	for _, file := range files {
		if _, safe := companionName(file.Path); !safe {
			return nil
		}
		set.Files = append(set.Files, history.Companion{Path: file.Path, Fingerprint: j.Fingerprint(file.Path, file.Data, true)})
	}
	return set
}

type undoCompanion struct {
	file     composeSnapshot
	metadata history.Companion
}

func readUndoCompanions(root *os.Root, j *history.Journal, entry history.Entry) ([]undoCompanion, error) {
	if entry.Companions == nil {
		return nil, nil
	}
	if len(entry.Companions.Files) != entry.FileCount-1 {
		return nil, errors.New("history does not contain a complete companion manifest")
	}
	companions := make([]undoCompanion, 0, len(entry.Companions.Files))
	seen := map[string]bool{strings.ToLower(entry.Target): true}
	for _, metadata := range entry.Companions.Files {
		name, safe := companionName(metadata.Path)
		key := strings.ToLower(name)
		if !safe || seen[key] || !projectReference(root, filepath.ToSlash(name)) {
			return nil, fmt.Errorf("cannot safely access recorded companion %q", metadata.Path)
		}
		seen[key] = true
		file, err := readCompose(root, name)
		if err != nil || file.info == nil {
			return nil, fmt.Errorf("recorded companion %q is missing or is not a readable regular file", metadata.Path)
		}
		if err := verifyUndoCompanion(root, j, metadata, file); err != nil {
			return nil, err
		}
		companions = append(companions, undoCompanion{file, metadata})
	}
	return companions, nil
}

func verifyUndoCompanion(root *os.Root, j *history.Journal, metadata history.Companion, snapshot composeSnapshot) error {
	file, err := root.Open(snapshot.name)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if snapshot.info == nil || !os.SameFile(snapshot.info, info) {
		return fmt.Errorf("companion %q changed during verification", metadata.Path)
	}
	matches, err := j.CompanionMatches(metadata, snapshot.data, file)
	if err != nil {
		return err
	}
	if !matches {
		return fmt.Errorf("companion %q was edited, replaced, or relinked. Review it before making manual edits", metadata.Path)
	}
	return nil
}

// Check surviving YAML layers, including a recorded base with a custom name.
// The restored target is checked in memory so the paths removed by the inverse
// do not count as surviving references.
func checkCompanionReferences(root *os.Root, target, base string, restored []byte, companions []undoCompanion) error {
	dir, err := filepath.Abs(root.Name())
	if err != nil {
		return err
	}
	owned := make(map[string]bool, len(companions))
	for _, companion := range companions {
		owned[strings.ToLower(companion.file.name)] = true
	}
	check := func(name string, data []byte) error {
		mapping, err := parseMapping(bytes.TrimPrefix(data, bom))
		if err != nil {
			return fmt.Errorf("cannot verify companion references in %q", name)
		}
		if mapping == nil {
			return nil
		}
		layerDir := filepath.Dir(name)
		layer, err := root.OpenRoot(layerDir)
		if err != nil {
			return err
		}
		defer layer.Close()
		referenceDirs := []string{"."}
		if layerDir != "." {
			referenceDirs = append(referenceDirs, layerDir)
		}
		for _, referenceDir := range referenceDirs {
			scope := root
			if referenceDir != "." {
				scope = layer
			}
			refs := cleanupReferences{dir: filepath.Join(dir, referenceDir), paths: make(map[string]bool), scope: scope}
			if err := refs.walk(mapping); err != nil {
				return fmt.Errorf("cannot verify companion references in %q. Resolve external or dynamic Compose paths before undo", name)
			}
			for _, companion := range companions {
				path := strings.ToLower(filepath.Join(dir, companion.file.name))
				for source := range refs.paths {
					if rel, err := filepath.Rel(source, path); err == nil && filepath.IsLocal(rel) {
						return fmt.Errorf("companion %q may still be referenced by %q. Review the project before removing it", companion.metadata.Path, name)
					}
				}
			}
		}
		return nil
	}
	if err := check(target, restored); err != nil {
		return err
	}
	if base != "" {
		if !composeFileName(base) {
			return errors.New("the recorded base Compose path is invalid")
		}
		file, err := readCompose(root, base)
		if err != nil || file.info == nil {
			return fmt.Errorf("cannot verify references in the recorded base Compose file %q", base)
		}
		if err := check(base, file.data); err != nil {
			return err
		}
	}
	return fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("cannot inspect project path %q for companion references", path)
		}
		if entry.IsDir() {
			if path != "." && slices.Contains([]string{lockName, cleanupRecordsDir, ".git"}, entry.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		name := filepath.FromSlash(path)
		if strings.EqualFold(name, target) || strings.EqualFold(name, base) || owned[strings.ToLower(name)] {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("cannot verify companion references through symbolic link %q", path)
		}
		if !slices.Contains([]string{".yaml", ".yml"}, strings.ToLower(filepath.Ext(name))) {
			return nil
		}
		file, err := readCompose(root, name)
		if err != nil || file.info == nil {
			return fmt.Errorf("cannot inspect YAML file %q for companion references", path)
		}
		return check(name, file.data)
	})
}

type stagedCompanion struct {
	original string
	moved    composeSnapshot
	metadata history.Companion
}

func stageUndoCompanions(root *os.Root, j *history.Journal, companions []undoCompanion, staged *[]stagedCompanion, created *[]string) error {
	if err := root.Mkdir(undoCompanionDir, 0o700); err != nil {
		return fmt.Errorf("create fresh companion staging directory: %w", err)
	}
	*created = append(*created, undoCompanionDir)
	// Verify that every original file can be linked across to the staging
	// area before moving any of them. A filesystem may support rename alone.
	probe := filepath.Join(undoCompanionDir, ".link-check")
	for _, companion := range companions {
		if !projectReference(root, filepath.ToSlash(companion.file.name)) {
			return fmt.Errorf("companion path %q changed during undo", companion.file.name)
		}
		if err := root.Link(companion.file.name, probe); err != nil {
			return fmt.Errorf("check whether %q supports safe rollback: %w", companion.file.name, err)
		}
		linked, err := root.Lstat(probe)
		if removeErr := root.Remove(probe); removeErr != nil {
			return fmt.Errorf("remove companion rollback probe %q: %w", probe, removeErr)
		}
		if err != nil || !os.SameFile(companion.file.info, linked) {
			return fmt.Errorf("companion %q changed during rollback verification", companion.file.name)
		}
	}
	for _, companion := range companions {
		name := companion.file.name
		destination := filepath.Join(undoCompanionDir, name)
		if err := createParents(root, filepath.Dir(destination), created); err != nil {
			return err
		}
		if !projectReference(root, filepath.ToSlash(name)) {
			return fmt.Errorf("companion path %q changed during undo", name)
		}
		if _, err := root.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("cannot use occupied companion staging path %q", destination)
		}
		if err := root.Rename(name, destination); err != nil {
			return fmt.Errorf("stage companion %q: %w", name, err)
		}
		moved, err := readCompose(root, destination)
		*staged = append(*staged, stagedCompanion{name, moved, companion.metadata})
		if err != nil {
			return err
		}
		if err := verifyUndoCompanion(root, j, companion.metadata, moved); err != nil {
			return err
		}
	}
	return nil
}

func verifyStagedCompanions(root *os.Root, j *history.Journal, staged []stagedCompanion) error {
	for _, item := range staged {
		if err := checkUnchanged(root, item.moved); err != nil {
			return err
		}
		if err := verifyUndoCompanion(root, j, item.metadata, item.moved); err != nil {
			return err
		}
	}
	return nil
}

func finishUndoCompanions(root *os.Root, staged []stagedCompanion, dirs []string, applied bool) (err error) {
	for _, item := range slices.Backward(staged) {
		stagedPath := filepath.Join(root.Name(), item.moved.name)
		var finishErr error
		if item.moved.info == nil {
			finishErr = errors.New("the staged file could not be verified")
		} else if finishErr = checkUnchanged(root, item.moved); finishErr == nil {
			if applied {
				finishErr = root.Remove(item.moved.name)
			} else if !projectReference(root, filepath.ToSlash(item.original)) {
				finishErr = errors.New("the original path cannot be verified")
			} else {
				finishErr = restoreMovedFile(root, item.moved.name, item.original)
			}
		}
		if finishErr != nil {
			err = errors.Join(err, fmt.Errorf("inspect the staged companion at %q: %w", stagedPath, finishErr))
		}
	}
	if err == nil {
		for _, dir := range slices.Backward(dirs) {
			if removeErr := root.Remove(dir); removeErr != nil {
				err = errors.Join(err, fmt.Errorf("remove companion staging directory %q: %w", dir, removeErr))
			}
		}
	}
	return err
}
