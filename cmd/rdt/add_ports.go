package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/rivo/tview"

	"rdt/internal/add"
)

func portReport(change add.ChangeResult) string {
	var report strings.Builder
	for _, mapping := range change.Ports {
		fmt.Fprintln(&report, "Published port", mapping)
	}
	for _, warning := range change.PortWarnings {
		fmt.Fprintln(&report, warning)
	}
	return report.String()
}

func manualPort(conflict *add.PortConflict, value string) (uint16, error) {
	number, err := strconv.ParseUint(strings.TrimSpace(value), 10, 16)
	port := uint16(number)
	if err != nil || port < conflict.Min || port > conflict.Max {
		return 0, fmt.Errorf("enter a host port between %d and %d", conflict.Min, conflict.Max)
	}
	return port, nil
}

func wizardPort(conflict *add.PortConflict, out io.Writer, read func(string, bool) (string, error)) (uint16, error) {
	if _, err := fmt.Fprintln(out, conflict); err != nil {
		return 0, err
	}
	prompt := "Enter a host port"
	if conflict.Alternate != 0 {
		prompt += fmt.Sprintf(", a for %d", conflict.Alternate)
	} else if _, err := fmt.Fprintln(out, "No available alternate host port could be verified."); err != nil {
		return 0, err
	}
	if conflict.CanDisable {
		prompt += ", d to disable publication"
	}
	prompt += ", or Enter to cancel "
	for {
		answer, err := read(prompt, false)
		if err != nil {
			return 0, err
		}
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "":
			return 0, io.EOF
		case "a":
			if conflict.Alternate != 0 {
				return conflict.Alternate, nil
			}
		case "d":
			if conflict.CanDisable {
				return 0, nil
			}
		}
		port, err := manualPort(conflict, answer)
		if err == nil {
			return port, nil
		}
		if _, writeErr := fmt.Fprintln(out, err); writeErr != nil {
			return 0, writeErr
		}
	}
}

func (ui *serviceTUI) choosePort(id string, conflict *add.PortConflict, choose func(uint16), back func()) {
	list := tview.NewList().ShowSecondaryText(false)
	show := func() {
		ui.showWithTarget(id+" · Port conflict", "↑/↓ Select   Enter Confirm   Esc Edit parameters", list, list, back)
		message := conflict.Error()
		if conflict.Alternate == 0 {
			message += " No available alternate host port could be verified."
		}
		ui.status.SetText(message)
	}
	if conflict.Alternate != 0 {
		list.AddItem(fmt.Sprintf("Use available host port %d", conflict.Alternate), "", 0, func() { choose(conflict.Alternate) })
	}
	list.AddItem("Enter a host port", "", 0, func() {
		field := tview.NewInputField().SetLabel(fmt.Sprintf("Host port (%d–%d)", conflict.Min, conflict.Max))
		form := tview.NewForm().SetItemPadding(0).AddFormItem(field)
		form.AddButton("Save", func() {
			port, err := manualPort(conflict, field.GetText())
			if err != nil {
				ui.status.SetText(err.Error())
				return
			}
			choose(port)
		})
		ui.showWithTarget(id+" · Host port", "Tab Move   Enter Select   Esc Back", form, form, show)
	})
	if conflict.CanDisable {
		list.AddItem("Disable publication", "", 0, func() { choose(0) })
	}
	list.AddItem("Cancel", "", 0, back)
	show()
}
