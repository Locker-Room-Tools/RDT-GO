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

type UndoResult struct {
	ChangeResult
	OperationID int64 `json:"operation_id"`
}

func Undo(path string, dryRun bool) (UndoResult, error) {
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
	result := UndoResult{
		OperationID: plan.id,
		ChangeResult: ChangeResult{
			ProjectDir: filepath.ToSlash(dir),
			Files:      []FileChange{{Path: plan.target.name, Action: "update"}},
		},
	}
	if plan.restored == nil {
		result.Files[0].Action = "remove"
	}
	if dryRun {
		result.Status, result.Diff = Planned, plan.diff()
		return result, nil
	}
	applied, err := apply(root, plan.target, nil, plan.restored, nil, false, historyEntry(history.Undo, plan.target, 1, nil), plan.id)
	if applied {
		result.Status = Applied
	}
	if err != nil {
		return result, &Failure{Kind: ApplyFailure, Err: err}
	}
	return result, nil
}

type undoPlan struct {
	id       int64
	target   composeSnapshot
	restored []byte // nil means the original operation created the file.
	edits    []composeEdit
}

func planUndo(root *os.Root, requested string) (undoPlan, error) {
	if _, err := root.Lstat(lockName); err == nil {
		return undoPlan{}, errors.New("the Compose project has an active or interrupted write")
	} else if !errors.Is(err, os.ErrNotExist) {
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
	if err := checkArtifacts(root, entry.Target, nil); err != nil {
		return undoPlan{}, err
	}
	target, err := readCompose(root, entry.Target)
	if err != nil {
		return undoPlan{}, err
	}
	if target.info == nil {
		return undoPlan{}, errors.New("the Compose file from the history entry is missing")
	}
	matches, err := publicationMatches(root, journal, entry, target)
	if err != nil {
		return undoPlan{}, err
	}
	if !matches {
		return undoPlan{}, errors.New("the Compose file or its identity changed after the recorded operation")
	}
	plan := undoPlan{id: entry.ID, target: target}
	if len(entry.Before) == 0 && len(entry.Inverse) == 0 {
		return plan, nil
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
	return plan, nil
}

func reversibleEntry(journal *history.Journal, requested string) (history.Entry, error) {
	entries, err := journal.Entries()
	if err != nil {
		return history.Entry{}, err
	}
	if len(entries) == 0 {
		return history.Entry{}, errors.New("the project has no recorded operations")
	}
	latest := entries[0]
	if latest.Status != history.Committed {
		return history.Entry{}, fmt.Errorf("history entry %d is %s", latest.ID, latest.Status)
	}
	if !latest.Reversible || latest.FileCount != 1 || (latest.Operation != history.Add && latest.Operation != history.Batch) {
		return history.Entry{}, fmt.Errorf("history entry %d (%s) cannot be undone", latest.ID, latest.Operation)
	}
	if requested != "" && requested != latest.Target {
		return history.Entry{}, fmt.Errorf("history entry %d targets %q", latest.ID, latest.Target)
	}
	return latest, nil
}

func (p undoPlan) diff() string {
	var out bytes.Buffer
	if p.restored == nil {
		fmt.Fprintf(&out, "--- %s\n+++ /dev/null\n", diffPath("a/"+p.target.name))
		lines := diffLines(p.target.data)
		fmt.Fprintf(&out, "@@ -1,%d +0,0 @@\n", len(lines))
		printLines(&out, '-', lines, true)
	} else {
		writeDiff(&out, p.target.name, p.target.data, p.edits, true, true)
	}
	return out.String()
}
