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
			matches, err := publicationMatches(root, journal, entry, current, false)
			if err != nil {
				return fmt.Errorf("verify history target for entry %d: %w", entry.ID, err)
			}
			if matches {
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
	if (operation != history.Add && operation != history.Batch) || files != 1 {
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
