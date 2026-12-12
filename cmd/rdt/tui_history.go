package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"rdt/internal/add"
)

func (ui *serviceTUI) openProjectHistory(back func()) {
	list := tview.NewList().ShowSecondaryText(false)
	dir := filepath.Dir(ui.paths.Output)
	refresh := func() { ui.openProjectHistory(back) }
	var result add.HistoryResult
	var err error
	if !ui.needsTarget {
		result, err = add.History(dir)
	}
	for _, entry := range result.Entries {
		label := fmt.Sprintf("%d  %s  %s  %s  %q", entry.ID, entry.Time.Format(time.RFC3339), entry.Status, entry.Operation, entry.Target)
		list.AddItem(tview.Escape(label), "", 0, nil)
	}
	list.SetSelectedFunc(func(index int, _, _ string, _ rune) {
		ui.openHistoryEntry(dir, result.Entries[index].ID, refresh)
	})
	list.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyF3 {
			ui.chooseComposeFiles(refresh)
			return nil
		}
		return event
	})
	ui.showWithTarget("Project history", "↑/↓ Select   Enter Details   F3 Compose files   Esc Catalog", list, list, back)
	switch {
	case ui.needsTarget:
		ui.status.SetText("Choose a Compose file with F3 to select a project.")
	case err != nil:
		ui.status.SetText("Unable to read or recover project history. Inspect the project with rdt doctor.")
	case len(result.Entries) == 0:
		ui.status.SetText("No project history.")
	}
}

func (ui *serviceTUI) openHistoryEntry(dir string, id int64, back func()) {
	report, err := add.HistoryShow(dir, id)
	if err != nil {
		text := tview.NewTextView().SetText("Unable to inspect this entry. Reopen project history or inspect the project with rdt doctor.")
		ui.show("History entry unavailable", "Esc History", text, text, back)
		return
	}
	entry := report.Entry
	text := fmt.Sprintf("%s  %s  %s\nRecorded target %q\nFiles %d\n\n",
		entry.Time.Format(time.RFC3339), entry.Status, entry.Operation, entry.Target, entry.FileCount)
	keys := "↑/↓ Scroll   Esc History"
	if report.UndoEligible {
		text += "Undo eligible. Press p to review the redacted preview."
		keys = "↑/↓ Scroll   p Preview undo   Esc History"
	} else {
		text += "Undo unavailable. " + report.UndoReason
	}
	text += fmt.Sprintf("\n\nHistory directory %q", report.StateDir)
	details := tview.NewTextView().SetText(text)
	ui.show(fmt.Sprintf("History entry %d", id), keys, details, details, back)
	if report.UndoEligible {
		details.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
			if event.Key() == tcell.KeyRune && event.Rune() == 'p' {
				reopen := func() { ui.openHistoryEntry(dir, id, back) }
				ui.previewHistoryUndo(filepath.Join(dir, entry.Target), id, reopen, back)
				return nil
			}
			return event
		})
	}
}

func (ui *serviceTUI) previewHistoryUndo(path string, id int64, back, refresh func()) {
	plans := make(chan add.UndoResult)
	decisions := make(chan bool)
	done := make(chan tuiResult)
	go func() {
		result, err := add.UndoConfirmed(path, id, func(plan add.UndoResult) bool {
			plans <- plan
			return <-decisions
		})
		done <- tuiResult{result.ChangeResult, err}
	}()

	var plan add.UndoResult
	select {
	case <-done:
		back()
		ui.status.SetText("Undo preview unavailable. Check the current entry and project state.")
		return
	case plan = <-plans:
		ui.confirm = func(apply bool) tuiResult {
			decisions <- apply
			return <-done
		}
	}

	diff := newDiffView(plan.Diff)
	undo := tview.NewButton("Confirm Undo").SetSelectedFunc(func() {
		result := ui.finishPreview(true)
		if result.change.Status != add.Applied {
			back()
			ui.status.SetText("Undo failed. Review the project and build a new preview to retry.")
			return
		}
		ui.appliedPaths = append(ui.appliedPaths, path)
		refresh()
		if result.err != nil {
			err := errors.New("undo applied with a recovery error. Inspect the project with rdt doctor")
			ui.partialErr = errors.Join(ui.partialErr, err)
			ui.status.SetText(err.Error())
			return
		}
		ui.status.SetText(fmt.Sprintf("Undid history entry %d.", plan.OperationID))
	})
	diff.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyTab || key == tcell.KeyBacktab {
			ui.app.SetFocus(undo)
		}
	})
	undo.SetExitFunc(func(tcell.Key) { ui.app.SetFocus(diff) })
	button := tview.NewFlex().AddItem(undo, 16, 0, false)
	body := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(diff, 0, 1, true).AddItem(button, 1, 0, false)
	ui.show(fmt.Sprintf("Undo history entry %d · Preview\nTarget %q", plan.OperationID, path),
		"↑/↓ Scroll   Tab Focus Confirm Undo   Enter Confirm   Esc Cancel", body, diff, func() {
			ui.finishPreview(false)
			back()
		})
}
