package main

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"rdt/internal/add"
)

func (ui *serviceTUI) openRemovalPicker(back func()) {
	names, err := add.RemovableServices(ui.paths)
	list := tview.NewList().ShowSecondaryText(false)
	showPicker := func() { ui.openRemovalPicker(back) }
	for _, name := range names {
		list.AddItem(tview.Escape(fmt.Sprintf("%q", name)), "", 0, nil)
	}
	list.SetSelectedFunc(func(index int, _, _ string, _ rune) {
		ui.previewRemoval(names[index], showPicker)
	})
	list.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyF3 {
			ui.chooseComposeFiles(showPicker)
			return nil
		}
		return event
	})
	ui.showWithTarget("Remove service · Entries in write target", "↑/↓ Select   Enter Preview   F3 Compose files   Esc Catalog", list, list, back)
	switch {
	case err != nil:
		ui.status.SetText(err.Error())
	case len(names) == 0:
		ui.status.SetText("No service entries in the selected Compose write target.")
	}
}

func (ui *serviceTUI) previewRemoval(name string, showPicker func()) {
	// Keep the same Compose snapshots from preview through confirmation.
	plans := make(chan add.RemoveResult)
	decisions := make(chan bool)
	done := make(chan tuiResult)
	go func() {
		result, err := add.RemoveConfirmed(ui.paths, name, func(plan add.RemoveResult) (bool, error) {
			plans <- plan
			return <-decisions, nil
		})
		done <- tuiResult{result.ChangeResult, err}
	}()

	var plan add.RemoveResult
	select {
	case result := <-done:
		ui.status.SetText(result.err.Error())
		return
	case plan = <-plans:
		ui.confirm = func(apply bool) tuiResult {
			decisions <- apply
			return <-done
		}
	}

	var preview bytes.Buffer
	if len(plan.Dependents) == 0 {
		fmt.Fprintf(&preview, "No services still declare depends_on for %q.\n", plan.Service)
	}
	_ = (removeResult{plan}).writeText(&preview)
	diff := newDiffView(preview.String())
	remove := tview.NewButton("Remove").SetSelectedFunc(func() {
		result := ui.finishPreview(true)
		if result.change.Status == add.Applied {
			ui.appliedPaths = append(ui.appliedPaths, ui.paths.Output)
		}
		showPicker()
		switch {
		case result.err != nil && result.change.Status == add.Applied:
			ui.partialErr = errors.Join(ui.partialErr, result.err)
			ui.status.SetText(fmt.Sprintf("Removed %q. Review the project before continuing. %v", name, result.err))
		case result.err != nil:
			ui.status.SetText(fmt.Sprintf("Removal failed. Build a new preview to retry. %v", result.err))
		default:
			ui.status.SetText(fmt.Sprintf("Removed %q.", name))
		}
	})
	diff.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyTab || key == tcell.KeyBacktab {
			ui.app.SetFocus(remove)
		}
	})
	remove.SetExitFunc(func(tcell.Key) { ui.app.SetFocus(diff) })
	button := tview.NewFlex().AddItem(remove, 10, 0, false)
	body := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(diff, 0, 1, true).AddItem(button, 1, 0, false)
	ui.showWithTarget(fmt.Sprintf("Remove %q · Preview", name), "↑/↓ Scroll   Tab Focus Remove   Enter Confirm   Esc Cancel", body, diff, func() {
		ui.finishPreview(false)
		showPicker()
	})
}
