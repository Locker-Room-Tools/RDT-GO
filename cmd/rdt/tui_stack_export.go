package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"rdt/internal/add"
)

func (s *tuiStack) export() {
	requests, err := resolveCatalogRequests(s.dir, s.requests)
	if err != nil {
		s.message("Stack · Cannot save bundle", err.Error(), s.show)
		return
	}
	data, err := add.MarshalBundleDraft(s.dir, requests, s.profiles)
	if err != nil {
		s.message("Stack · Cannot save bundle", err.Error(), s.show)
		return
	}
	field := tview.NewInputField().SetLabel("File ").SetPlaceholder("bundle.yaml")
	field.SetDoneFunc(func(key tcell.Key) {
		if key != tcell.KeyEnter {
			return
		}
		path := field.GetText()
		if strings.TrimSpace(path) == "" {
			path = "bundle.yaml"
		}
		if err := writeStackBundle(path, data); err != nil {
			s.ui.status.SetText(err.Error())
			return
		}
		s.show()
		s.ui.status.SetText(fmt.Sprintf("Saved %q.", path))
	})
	body := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(field, 1, 0, true)
	s.ui.show("Save bundle YAML", "Enter Save   Esc Stack", body, field, s.show)
}

func writeStackBundle(path string, data []byte) error {
	// An exclusive open refuses existing files, directories, and symlinks.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("bundle path %q already exists", path)
		}
		return err
	}
	_, err = file.Write(data)
	return errors.Join(err, file.Close())
}
