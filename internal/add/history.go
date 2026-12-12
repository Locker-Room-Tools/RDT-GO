package add

import (
	"crypto/hmac"
	"errors"
	"fmt"
	"os"

	"rdt/internal/history"
)

type HistoryResult struct {
	StateDir string          `json:"state_dir"`
	Entries  []history.Entry `json:"entries"`
}

type HistoryShowResult struct {
	StateDir     string        `json:"state_dir"`
	Entry        history.Entry `json:"entry"`
	UndoEligible bool          `json:"undo_eligible"`
	UndoReason   string        `json:"undo_reason"`
}

func History(dir string) (HistoryResult, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return HistoryResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	defer root.Close()
	journal, err := history.Open(root, false)
	if err != nil {
		return HistoryResult{}, err
	}
	defer journal.Close()
	locked, err := journal.Lock(true)
	if err != nil {
		return HistoryResult{}, err
	}
	if locked {
		if err := recoverHistory(root, journal); err != nil {
			return HistoryResult{}, err
		}
	}
	entries, err := journal.Entries()
	return HistoryResult{StateDir: journal.Directory, Entries: entries}, err
}

// HistoryShow inspects a project-scoped record and checks whether undo can be
// planned. Undo still validates the project and file again when applying changes.
func HistoryShow(dir string, id int64) (HistoryShowResult, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return HistoryShowResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	defer root.Close()
	journal, err := history.Open(root, false)
	if err != nil {
		return HistoryShowResult{}, err
	}
	defer journal.Close()
	locked, err := journal.Lock(true)
	if err != nil {
		return HistoryShowResult{}, err
	}
	entries, err := journal.Entries()
	if err != nil {
		return HistoryShowResult{}, err
	}
	for _, entry := range entries {
		if entry.ID != id {
			continue
		}
		result := HistoryShowResult{StateDir: journal.Directory, Entry: entry}
		if err := checkHistoryUndo(root, journal, entry, entries[0].ID, locked); err != nil {
			result.UndoReason = err.Error()
		} else {
			result.UndoEligible = true
			result.UndoReason = "The entry passed the undo checks. Run rdt undo --dry-run for this project to preview the inverse"
		}
		return result, nil
	}
	return HistoryShowResult{}, &Failure{
		Kind: ProjectFailure,
		Err:  fmt.Errorf("history entry %d was not found in this project. Use rdt history to list the retained entries", id),
	}
}

func checkHistoryUndo(root *os.Root, journal *history.Journal, entry history.Entry, latestID int64, locked bool) error {
	if entry.ID != latestID {
		return fmt.Errorf("undo only considers the latest entry, which is %d in this project", latestID)
	}
	if err := checkUndoLock(root); err != nil {
		return err
	}
	if !locked {
		return errors.New("the project history is in use. Retry after active RDT commands finish")
	}
	if err := checkUndoEntry(entry); err != nil {
		return err
	}
	_, err := planUndoEntry(root, journal, entry)
	return err
}

func recoverHistory(root *os.Root, journal *history.Journal) error {
	entries, err := journal.Entries()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Status != history.Pending {
			continue
		}
		status := history.Interrupted
		if entry.Operation == history.Undo && entry.Companions != nil {
			// A compound undo may have moved only some files. Keep every staged
			// path for manual recovery even if the primary Compose file matches.
			if err := journal.Finish(entry.ID, status); err != nil {
				return err
			}
			continue
		}
		current, err := readCompose(root, entry.Target)
		if err == nil && current.info == nil && entry.Operation == history.Undo && len(entry.After) == 0 {
			// A completed deletion moves the authenticated file into the private lock directory.
			current, err = readCompose(root, undoStagingPath)
			entry.After = entry.Before
		}
		if err != nil && !errors.Is(err, errNonRegularCompose) {
			return fmt.Errorf("read history target for entry %d: %w", entry.ID, err)
		}
		if current.info != nil {
			matches, err := publicationMatches(root, journal, entry, current, entry.Operation == history.BundleApply)
			if err != nil {
				return fmt.Errorf("verify history target for entry %d: %w", entry.ID, err)
			}
			_, companionErr := readUndoCompanions(root, journal, entry)
			hasCompanionProof := entry.Operation != history.BundleApply || entry.FileCount == 1 || entry.Companions != nil
			if matches && companionErr == nil && hasCompanionProof {
				status = history.Committed
			}
		}
		if err := journal.Finish(entry.ID, status); err != nil {
			return err
		}
	}
	return nil
}

func publicationMatches(root *os.Root, journal *history.Journal, entry history.Entry, current composeSnapshot, singleLink bool) (bool, error) {
	if !hmac.Equal(journal.Fingerprint(entry.Target, current.data, true), entry.After) {
		return false, nil
	}
	file, err := root.Open(current.name)
	if err != nil {
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	if !os.SameFile(info, current.info) {
		return false, errors.New("the history target changed during verification")
	}
	matches, links, err := journal.PublicationMatches(entry, file)
	return matches && (!singleLink || links == 1), err
}

func historyEntry(operation history.Operation, target composeSnapshot, files int, edits []composeEdit) history.Entry {
	entry := history.Entry{Operation: operation, Target: target.name, FileCount: files}
	if operation != history.Add && operation != history.Batch {
		return entry
	}
	if target.info == nil {
		entry.Reversible = true
		return entry
	}
	var inverse []history.Range
	offset := 0
	for _, edit := range edits {
		if edit.remove != 0 {
			return entry
		}
		if len(edit.data) != 0 {
			inverse = append(inverse, history.Range{Offset: edit.offset + offset, Length: len(edit.data)})
			offset += len(edit.data)
		}
	}
	entry.Inverse = inverse
	entry.Reversible = offset != 0
	return entry
}
