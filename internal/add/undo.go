package add

import (
	"bytes"
	"crypto/hmac"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"rdt/internal/history"
)

const undoStagingPath = lockName + "/undo"
const undoReplacement = lockName + "/replacement"

type UndoResult struct {
	ChangeResult
	OperationID int64 `json:"operation_id"`
}

func Undo(path string, dryRun bool) (UndoResult, error) {
	return undo(path, dryRun, 0, nil)
}

// UndoConfirmed plans the selected entry and applies the same plan only after
// confirmation. The write transaction rechecks the journal entry and all files.
func UndoConfirmed(path string, id int64, confirm func(UndoResult) bool) (UndoResult, error) {
	if id < 1 || confirm == nil {
		return UndoResult{}, &Failure{Kind: InputFailure, Err: errors.New("undo requires a selected history entry and confirmation")}
	}
	return undo(path, false, id, confirm)
}

func undo(path string, dryRun bool, id int64, confirm func(UndoResult) bool) (UndoResult, error) {
	dir, requested := ".", ""
	if path != "" {
		dir, requested = filepath.Dir(path), filepath.Base(path)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return UndoResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	defer root.Close()
	plan, err := planUndo(root, requested)
	if err != nil {
		return UndoResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	if id != 0 && plan.entry.ID != id {
		return UndoResult{}, &Failure{Kind: ProjectFailure, Err: errors.New("the selected history entry is no longer the latest operation")}
	}
	result := UndoResult{
		OperationID: plan.entry.ID,
		ChangeResult: ChangeResult{
			ProjectDir: filepath.ToSlash(dir),
			Files:      []FileChange{{Path: plan.target.name, Action: "update"}},
		},
	}
	if plan.restored == nil {
		result.Files[0].Action = "remove"
	}
	for _, companion := range plan.companions {
		result.Files = append(result.Files, FileChange{Path: companion.metadata.Path, Action: "remove"})
	}
	if dryRun || confirm != nil {
		result.Status, result.Diff = Planned, plan.diff()
		if dryRun || !confirm(result) {
			return result, nil
		}
		result.Status, result.Diff = "", ""
		current, currentErr := os.Stat(dir)
		opened, openedErr := root.Stat(".")
		if currentErr != nil || openedErr != nil || !os.SameFile(current, opened) {
			return result, &Failure{Kind: ApplyFailure, Err: errors.New("the Compose project directory changed after the undo preview")}
		}
	}
	applied, err := apply(root, plan.target, nil, plan.restored, nil, false, historyEntry(history.Undo, plan.target, len(result.Files), nil), writeOptions{undo: &plan.entry})
	if applied {
		result.Status = Applied
	}
	if err != nil {
		return result, &Failure{Kind: ApplyFailure, Err: err}
	}
	return result, nil
}

type undoPlan struct {
	entry      history.Entry
	target     composeSnapshot
	restored   []byte // nil means the original operation created the file.
	edits      []composeEdit
	companions []undoCompanion
}

func planUndo(root *os.Root, requested string) (undoPlan, error) {
	if err := checkUndoLock(root); err != nil {
		return undoPlan{}, err
	}
	journal, err := history.Open(root, false)
	if err != nil {
		return undoPlan{}, err
	}
	defer journal.Close()
	entry, err := reversibleEntry(journal, requested)
	if err != nil {
		return undoPlan{}, err
	}
	return planUndoEntry(root, journal, entry)
}

func checkUndoLock(root *os.Root) error {
	if _, err := root.Lstat(lockName); err == nil {
		if info, err := root.Lstat(undoCompanionDir); err == nil && info.IsDir() {
			return fmt.Errorf("the Compose project has an active or interrupted write. Check for a running RDT writer and preserve staged companions at %q for recovery", filepath.Join(root.Name(), undoCompanionDir))
		}
		return errors.New("the Compose project has an active or interrupted write. Wait for active writes to finish or follow the project lock recovery instructions")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func planUndoEntry(root *os.Root, journal *history.Journal, entry history.Entry) (undoPlan, error) {
	if err := checkArtifacts(root, entry.Target, nil); err != nil {
		return undoPlan{}, err
	}
	target, err := readCompose(root, entry.Target)
	if err != nil {
		return undoPlan{}, err
	}
	if target.info == nil {
		return undoPlan{}, fmt.Errorf("the recorded Compose file %q is missing. Check the project files", entry.Target)
	}
	matches, err := publicationMatches(root, journal, entry, target, true)
	if err != nil {
		return undoPlan{}, err
	}
	if !matches {
		return undoPlan{}, fmt.Errorf("the recorded Compose file %q changed, was replaced, or has additional hard links. Review it before making manual edits", entry.Target)
	}
	plan := undoPlan{entry: entry, target: target}
	if len(entry.Before) == 0 && len(entry.Inverse) == 0 {
		return plan.checkCompanions(root, journal, entry)
	}
	if len(entry.Inverse) == 0 {
		return undoPlan{}, errors.New("the history entry has no inverse edits")
	}
	plan.restored = make([]byte, 0, len(target.data))
	cursor := 0
	for _, added := range entry.Inverse {
		if added.Offset < cursor || added.Length <= 0 || added.Offset > len(target.data)-added.Length {
			return undoPlan{}, errors.New("the history entry contains an invalid inverse edit")
		}
		plan.restored = append(plan.restored, target.data[cursor:added.Offset]...)
		plan.edits = append(plan.edits, composeEdit{offset: added.Offset, remove: added.Length})
		cursor = added.Offset + added.Length
	}
	plan.restored = append(plan.restored, target.data[cursor:]...)
	if !hmac.Equal(journal.Fingerprint(target.name, plan.restored, true), entry.Before) {
		return undoPlan{}, errors.New("the inverse does not match the previous Compose file")
	}
	return plan.checkCompanions(root, journal, entry)
}

func (p undoPlan) checkCompanions(root *os.Root, j *history.Journal, entry history.Entry) (undoPlan, error) {
	if entry.Companions == nil {
		return p, nil
	}
	companions, err := readUndoCompanions(root, j, entry)
	if err != nil {
		return undoPlan{}, err
	}
	if err := checkCompanionReferences(root, entry.Target, entry.Companions.Base, p.restored, companions); err != nil {
		return undoPlan{}, err
	}
	p.companions = companions
	return p, nil
}

func reversibleEntry(journal *history.Journal, requested string) (history.Entry, error) {
	entries, err := journal.Entries()
	if err != nil {
		return history.Entry{}, err
	}
	if len(entries) == 0 {
		return history.Entry{}, errors.New("the project has no recorded operations. Use rdt history -f <file> to check another project")
	}
	latest := entries[0]
	if err := checkUndoEntry(latest); err != nil {
		return history.Entry{}, err
	}
	if requested != "" && requested != latest.Target {
		return history.Entry{}, fmt.Errorf("history entry %d targets %q. Rerun undo with that file", latest.ID, latest.Target)
	}
	return latest, nil
}

func checkUndoEntry(entry history.Entry) error {
	switch {
	case entry.Status == history.Pending:
		return fmt.Errorf("history entry %d is pending. Wait for active writes to finish and run rdt history to check again", entry.ID)
	case entry.Status == history.Interrupted:
		if entry.Operation == history.Undo && entry.Companions != nil {
			return fmt.Errorf("history entry %d is an interrupted companion undo. Inspect the project files and any copies under %q before manual recovery", entry.ID, undoCompanionDir)
		}
		return fmt.Errorf("history entry %d is interrupted. Inspect the project files and follow the recovery instructions", entry.ID)
	case entry.Status != history.Committed:
		return fmt.Errorf("history entry %d is %s", entry.ID, entry.Status)
	case entry.Operation != history.Add && entry.Operation != history.Batch:
		return fmt.Errorf("history entry %d (%s) cannot be undone. Undo supports add and add batch", entry.ID, entry.Operation)
	case entry.FileCount != 1 && (entry.Companions == nil || len(entry.Companions.Files) != entry.FileCount-1):
		return fmt.Errorf("history entry %d (%s) cannot be undone. No complete companion ownership record was saved", entry.ID, entry.Operation)
	case !entry.Reversible:
		return fmt.Errorf("history entry %d (%s) cannot be undone. No inverse was recorded", entry.ID, entry.Operation)
	}
	return nil
}

func (p undoPlan) diff() string {
	var out bytes.Buffer
	if p.restored == nil {
		writeUndoDelete(&out, p.target.name, p.target.data)
	} else {
		writeDiff(&out, p.target.name, p.target.data, p.edits, true, true)
	}
	for _, companion := range p.companions {
		writeUndoDelete(&out, companion.metadata.Path, companion.file.data)
	}
	return out.String()
}

func writeUndoDelete(out *bytes.Buffer, name string, data []byte) {
	fmt.Fprintf(out, "--- %s\n+++ /dev/null\n", diffPath("a/"+name))
	lines := diffLines(data)
	fmt.Fprintf(out, "@@ -1,%d +0,0 @@\n", len(lines))
	printLines(out, '-', lines, true)
}

func publishUndo(root *os.Root, target composeSnapshot, restored []byte, journal *history.Journal, latest history.Entry, bind func(*os.File) error, created *[]string) (applied, kept bool, err error) {
	prepare := bind
	if restored == nil {
		prepare = nil
	}
	if err := writeNew(root, undoReplacement, restored, target.info.Mode().Perm(), created, prepare); err != nil {
		return false, false, fmt.Errorf("stage undo: %w", err)
	}
	// Both publication and rollback need a non-overwriting filesystem operation.
	probe := lockName + "/link-check"
	if err := root.Link(undoReplacement, probe); err != nil {
		return false, false, fmt.Errorf("check whether the project supports safe undo: %w", err)
	}
	*created = append(*created, probe)
	if err := root.Remove(probe); err != nil {
		return false, false, err
	}
	*created = (*created)[:len(*created)-1]
	if restored == nil {
		if err := root.Remove(undoReplacement); err != nil {
			return false, false, err
		}
		*created = (*created)[:len(*created)-1]
	}

	if err := root.Rename(target.name, undoStagingPath); err != nil {
		return false, false, fmt.Errorf("move Compose into the undo staging area: %w", err)
	}
	kept = true
	defer func() {
		if applied {
			return
		}
		if restoreErr := restoreUndoFile(root, target.name); restoreErr != nil {
			err = errors.Join(err, fmt.Errorf("could not restore the moved file at %q: %w", filepath.Join(root.Name(), undoStagingPath), restoreErr))
			return
		}
		kept = false
	}()
	moved, err := readCompose(root, undoStagingPath)
	if err != nil {
		return false, kept, err
	}
	if moved.info == nil || !os.SameFile(moved.info, target.info) || moved.info.Mode() != target.info.Mode() || !bytes.Equal(moved.data, target.data) {
		return false, kept, errors.New("the Compose file changed during undo")
	}
	matches, err := publicationMatches(root, journal, latest, moved, true)
	if err != nil {
		return false, kept, err
	}
	if !matches {
		return false, kept, errors.New("the moved Compose file cannot be verified")
	}
	if restored == nil {
		file, err := root.Open(undoStagingPath)
		if err != nil {
			return false, kept, err
		}
		info, err := file.Stat()
		if err != nil || !os.SameFile(info, moved.info) {
			return false, kept, errors.Join(err, file.Close(), errors.New("the moved file changed during verification"))
		}
		if err := errors.Join(bind(file), file.Close()); err != nil {
			return false, kept, err
		}
		if _, err := root.Lstat(target.name); !errors.Is(err, os.ErrNotExist) {
			if err == nil {
				err = errors.New("another writer recreated the Compose file during undo")
			}
			return false, kept, err
		}
		return true, kept, nil
	}
	if err := root.Link(undoReplacement, target.name); err != nil {
		return false, kept, fmt.Errorf("publish restored Compose: %w", err)
	}
	if err := root.Remove(undoReplacement); err != nil {
		return true, kept, fmt.Errorf("changes applied, but could not remove staged replacement %q: %w", filepath.Join(root.Name(), undoReplacement), err)
	}
	return true, kept, nil
}

func restoreUndoFile(root *os.Root, target string) error {
	return restoreMovedFile(root, undoStagingPath, target)
}

func restoreMovedFile(root *os.Root, source, target string) error {
	info, err := root.Lstat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errNonRegularCompose
	}
	if err := root.Link(source, target); err != nil {
		return err
	}
	published, err := root.Lstat(target)
	if err != nil {
		return err
	}
	if !os.SameFile(info, published) {
		return errors.New("the restored path changed during rollback")
	}
	return root.Remove(source)
}
