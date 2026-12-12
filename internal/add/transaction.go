package add

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rdt/internal/history"
	"rdt/internal/preset"
)

const lockName = ".rdt-add.lock"

func checkArtifacts(root *os.Root, compose string, files []preset.File) error {
	planned := map[string]bool{lockName: true, cleanupRecordsDir: true}
	// Standalone validation has no target Compose file or filesystem to check.
	if root != nil {
		if planned[compose] || strings.EqualFold(compose, cleanupRecordsDir) || !filepath.IsLocal(compose) {
			return errors.New("invalid Compose filename")
		}
		planned[compose] = true
	}

	for _, file := range files {
		name, err := filepath.Localize(file.Path)
		if err != nil {
			return fmt.Errorf("invalid artifact path %q", file.Path)
		}
		if planned[name] || strings.EqualFold(name, cleanupRecordsDir) {
			return fmt.Errorf("conflicting output path %q", file.Path)
		}
		planned[name] = true
	}

	for _, file := range files {
		name := filepath.FromSlash(file.Path)
		for dir := filepath.Dir(name); dir != "."; dir = filepath.Dir(dir) {
			if planned[dir] || strings.EqualFold(dir, cleanupRecordsDir) {
				return fmt.Errorf("artifact %q has an output file as its parent", file.Path)
			}
			if root == nil {
				continue
			}
			info, err := root.Lstat(dir)
			if err == nil && !info.IsDir() {
				return fmt.Errorf("artifact %q has a parent that is not a directory: %s", file.Path, dir)
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("inspect parent of artifact %q: %w", file.Path, err)
			}
		}

		if root == nil {
			continue
		}
		_, err := root.Lstat(name)
		if err == nil {
			return &Conflict{
				Message: fmt.Sprintf("artifact %q already exists", file.Path),
				Hint:    "Review the existing file or use -f to generate in a different directory.",
			}
		}
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect artifact %q: %w", file.Path, err)
		}
	}
	return nil
}

type writeOptions struct {
	digestService string
	undo          *history.Entry
	managed       *managedWrite
	noHistory     bool
}

func apply(root *os.Root, target composeSnapshot, base *composeSnapshot, merged []byte, files []preset.File, secret bool, entry history.Entry, opts writeOptions, records ...cleanupRecord) (bool, error) {
	return withProjectWriteLock(root, func() (bool, error) {
		return applyLocked(root, target, base, merged, files, secret, entry, opts, records...)
	})
}

func withProjectWriteLock(root *os.Root, run func() (bool, error)) (applied bool, err error) {
	if err := root.Mkdir(lockName, 0o700); err != nil {
		return false, fmt.Errorf("lock Compose project: %w", err)
	}
	defer func() {
		if unlockErr := root.Remove(lockName); unlockErr != nil {
			if err == nil && applied {
				err = fmt.Errorf("changes applied, but could not remove project lock: %w", unlockErr)
			} else {
				err = errors.Join(err, fmt.Errorf("remove project lock: %w", unlockErr))
			}
		}
	}()
	return run()
}

func applyLocked(root *os.Root, target composeSnapshot, base *composeSnapshot, merged []byte, files []preset.File, secret bool, entry history.Entry, opts writeOptions, records ...cleanupRecord) (applied bool, err error) {
	undo, managed := opts.undo, opts.managed
	if opts.noHistory && (undo != nil || managed != nil || (entry.Operation != history.Add && entry.Operation != history.Batch)) {
		return false, errors.New("only additive generation can skip history")
	}
	var created []string
	var journal *history.Journal
	var latest history.Entry
	var keptUndoFile bool
	var companions []undoCompanion
	var companionStages []stagedCompanion
	var stagingDirs []string
	var writtenManagedFiles map[string]history.Companion
	deleting := undo != nil && merged == nil
	defer func() {
		if !applied {
			companionErr := finishUndoCompanions(root, companionStages, stagingDirs, false)
			err = errors.Join(err, companionErr)
			rolledBack := !keptUndoFile && companionErr == nil
			for _, name := range slices.Backward(created) {
				if companion, ok := writtenManagedFiles[name]; ok {
					if verifyErr := verifyManagedCompanion(root, journal, companion, name); verifyErr != nil {
						rolledBack = false
						err = errors.Join(err, verifyErr)
						continue
					}
				}
				if cleanupErr := root.Remove(name); cleanupErr != nil {
					rolledBack = false
					err = errors.Join(err, fmt.Errorf("roll back %s: %w", name, cleanupErr))
				}
			}
			if rolledBack && entry.ID != 0 {
				if abortErr := journal.Abort(entry.ID); abortErr != nil {
					err = errors.Join(err, fmt.Errorf("record project rollback in history: %w", abortErr))
				}
			} else if !rolledBack && (undo != nil || managed != nil) && entry.ID != 0 {
				if finishErr := journal.Finish(entry.ID, history.Interrupted); finishErr != nil {
					err = errors.Join(err, fmt.Errorf("record interrupted project write in history: %w", finishErr))
				}
			}
		} else if journal == nil {
			// An explicit history-free add has no undo or journal work to finalize.
			return
		} else if finishErr := journal.Finish(entry.ID, history.Committed); finishErr != nil {
			err = errors.Join(err, fmt.Errorf("changes applied, but history could not be finalized: %w", finishErr))
		} else {
			err = errors.Join(err, finishUndoCompanions(root, companionStages, stagingDirs, true))
			if keptUndoFile {
				original := target
				original.name = undoStagingPath
				if cleanupErr := checkUnchanged(root, original); cleanupErr != nil {
					err = errors.Join(err, fmt.Errorf("changes applied, but the moved file requires inspection at %q: %w", filepath.Join(root.Name(), undoStagingPath), cleanupErr))
				} else if cleanupErr := root.Remove(undoStagingPath); cleanupErr != nil {
					err = errors.Join(err, fmt.Errorf("changes applied, but could not remove moved file %q: %w", filepath.Join(root.Name(), undoStagingPath), cleanupErr))
				}
			}
		}
		if journal != nil {
			_ = journal.Close()
		}
	}()

	if base != nil {
		if err := checkUnchanged(root, *base); err != nil {
			return false, fmt.Errorf("check base Compose: %w", err)
		}
	}
	if err := checkArtifacts(root, target.name, files); err != nil {
		return false, err
	}
	if target.info != nil {
		if err := checkUnchanged(root, target); err != nil {
			return false, err
		}
	}
	if managed != nil {
		if err := managed.verify(); err != nil {
			return false, err
		}
	}
	var bind func(*os.File) error
	if !opts.noHistory {
		journal, err = history.Open(root, undo == nil)
		if err != nil {
			return false, fmt.Errorf("open project history: %w", err)
		}
		locked, err := journal.Lock(false)
		if err != nil {
			return false, fmt.Errorf("lock project history: %w", err)
		}
		if !locked {
			return false, errors.New("project history is missing")
		}
		if err := recoverHistory(root, journal); err != nil {
			return false, fmt.Errorf("recover project history: %w", err)
		}
		if entry.Operation == history.ImageDigest {
			if err := checkDigestOwnership(journal, target.name, opts.digestService); err != nil {
				return false, err
			}
		}
		if undo != nil {
			latest, err = reversibleEntry(journal, target.name)
			if err != nil {
				return false, err
			}
			matches, err := publicationMatches(root, journal, latest, target, true)
			if err != nil {
				return false, err
			}
			if !journal.SameOperation(latest, *undo) || !matches {
				return false, errors.New("the project changed while preparing undo")
			}
			if latest.Companions != nil {
				verified, err := planUndoEntry(root, journal, latest)
				if err != nil {
					return false, err
				}
				companions = verified.companions
				entry.Companions = latest.Companions
			}
		} else if managed != nil {
			if len(files) != 0 {
				entry.Companions = companionManifest(journal, base, files)
				if entry.Companions == nil {
					return false, errors.New("cannot verify generated companion files")
				}
				writtenManagedFiles = make(map[string]history.Companion, len(files))
			}
		} else if entry.Reversible && len(files) != 0 {
			entry.Companions = companionManifest(journal, base, files)
			entry.Reversible = entry.Companions != nil
			if !entry.Reversible {
				entry.Inverse = nil
			}
		}
		entry.Before = journal.Fingerprint(target.name, target.data, target.info != nil)
		entry.After = journal.Fingerprint(target.name, merged, !deleting)
		if managed != nil {
			err = journal.BeginManaged(&entry, managed.baseline, managed.ownership(journal))
		} else {
			err = journal.Begin(&entry)
		}
		if err != nil {
			return false, fmt.Errorf("start project history record: %w", err)
		}
		bind = func(file *os.File) error {
			if err := journal.BindPublication(entry, file); err != nil {
				return fmt.Errorf("record prepared project file in history: %w", err)
			}
			return nil
		}
	}

	if undo != nil {
		if len(companions) != 0 {
			if err := stageUndoCompanions(root, journal, companions, &companionStages, &stagingDirs); err != nil {
				return false, err
			}
			if err := checkCompanionReferences(root, target.name, latest.Companions.Base, merged, companions); err != nil {
				return false, err
			}
			if err := verifyStagedCompanions(root, journal, companionStages); err != nil {
				return false, err
			}
		}
		applied, keptUndoFile, err = publishUndo(root, target, merged, journal, latest, bind, &created)
		return applied, err
	}

	mode := os.FileMode(0o644)
	if secret {
		mode = 0o600
	}

	for i, artifact := range files {
		name := filepath.FromSlash(artifact.Path)
		if err := createParents(root, filepath.Dir(name), &created); err != nil {
			return false, err
		}
		var prepare func(*os.File) error
		if entry.Companions != nil {
			prepare = func(file *os.File) error {
				return journal.BindCompanion(&entry.Companions.Files[i], file)
			}
		}
		writeErr := writeNew(root, name, artifact.Data, mode, &created, prepare)
		if writtenManagedFiles != nil {
			// Creation can succeed before writing or syncing fails. Only
			// remove a file whose identity and contents we can still prove.
			writtenManagedFiles[name] = entry.Companions.Files[i]
		}
		if writeErr != nil {
			return false, fmt.Errorf("write artifact %q: %w", artifact.Path, writeErr)
		}
	}

	for _, record := range records {
		if err := writeCleanupRecord(root, record, &created); err != nil {
			return false, err
		}
	}

	verifyManagedPublication := func() error {
		if managed == nil {
			return nil
		}
		if err := managed.verify(); err != nil {
			return err
		}
		if _, err := readUndoCompanions(root, journal, entry); err != nil {
			return errors.New("cannot verify the newly written companion files")
		}
		return nil
	}
	if target.info == nil {
		if err := verifyManagedPublication(); err != nil {
			return false, err
		}
		if err := writeNew(root, target.name, merged, mode, &created, bind); err != nil {
			return false, fmt.Errorf("create Compose: %w", err)
		}
		return true, nil
	}

	staged := lockName + string(filepath.Separator) + rand.Text()
	mode = target.info.Mode().Perm()
	if secret {
		mode &= 0o600
	}
	if err := writeNew(root, staged, merged, mode, &created, bind); err != nil {
		return false, fmt.Errorf("stage Compose: %w", err)
	}

	if err := verifyManagedPublication(); err != nil {
		return false, err
	}
	if err := checkUnchanged(root, target); err != nil {
		return false, err
	}
	if err := root.Rename(staged, target.name); err != nil {
		return false, fmt.Errorf("publish Compose: %w", err)
	}
	return true, nil
}

func verifyManagedCompanion(root *os.Root, journal *history.Journal, companion history.Companion, name string) error {
	if !projectReference(root, companion.Path) {
		return errors.New("a generated companion changed during rollback and was left in place")
	}
	file, err := readCompose(root, name)
	if err != nil || file.info == nil || verifyUndoCompanion(root, journal, companion, file) != nil {
		return errors.New("a generated companion changed during rollback and was left in place")
	}
	return nil
}

func checkUnchanged(root *os.Root, expected composeSnapshot) error {
	current, err := readCompose(root, expected.name)
	if err != nil {
		return err
	}

	if current.info == nil || !os.SameFile(current.info, expected.info) || current.info.Mode() != expected.info.Mode() ||
		!bytes.Equal(current.data, expected.data) {
		return fmt.Errorf("the Compose file %q changed while preparing the update", expected.name)
	}
	return nil
}

func createParents(root *os.Root, dir string, created *[]string) error {
	if dir == "." {
		return nil
	}

	var name string
	for part := range strings.SplitSeq(dir, string(filepath.Separator)) {
		name = filepath.Join(name, part)
		info, err := root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			if err := root.Mkdir(name, 0o755); err != nil {
				return fmt.Errorf("create artifact directory %q: %w", name, err)
			}
			*created = append(*created, name)
			continue
		}

		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("artifact parent %q is not a directory", name)
		}
	}
	return nil
}

func writeNew(root *os.Root, name string, data []byte, mode os.FileMode, created *[]string, prepare func(*os.File) error) error {
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}

	*created = append(*created, name)
	if prepare != nil {
		if err := prepare(file); err != nil {
			return errors.Join(err, file.Close())
		}
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}
