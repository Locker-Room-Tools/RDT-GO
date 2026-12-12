package main

import (
	"errors"
	"maps"
	"os"
	"slices"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"rdt/internal/add"
)

func readStackDraft(path, dir string) (tuiStackDraft, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return tuiStackDraft{}, err
	}
	if !info.Mode().IsRegular() {
		return tuiStackDraft{}, errors.New("select a regular bundle file")
	}
	file, err := os.Open(path)
	if err != nil {
		return tuiStackDraft{}, err
	}
	defer file.Close()
	base, profiles, err := add.ParseCatalogDraft(file, dir)
	if err != nil {
		return tuiStackDraft{}, err
	}
	requests, err := resolveCatalogRequests(dir, base)
	if err != nil {
		return tuiStackDraft{}, err
	}
	if err := add.ValidateBundle(dir, requests); err != nil {
		return tuiStackDraft{}, err
	}
	return tuiStackDraft{requests: base, named: base[0].Name != "", profiles: profiles}, nil
}

func (s *tuiStack) openBundle() {
	field := tview.NewInputField().SetLabel("File ").SetPlaceholder("bundle.yaml")
	field.SetDoneFunc(func(key tcell.Key) {
		if key != tcell.KeyEnter {
			return
		}
		path := field.GetText()
		if path == "" {
			path = "bundle.yaml"
		}
		draft, err := readStackDraft(path, s.dir)
		if err != nil {
			s.ui.status.SetText(err.Error())
			return
		}
		replace := func() {
			*s.tuiStackDraft = draft
			s.show()
			s.ui.status.SetText("Opened bundle. Save to a new file to keep your changes.")
		}
		if len(s.requests) == 0 {
			replace()
			return
		}
		options := tview.NewList().ShowSecondaryText(false)
		options.AddItem("Keep current draft", "", 0, s.show)
		options.AddItem("Replace draft and discard unsaved changes", "", 0, replace)
		s.ui.show("Replace current draft?", "Enter Select   Esc Cancel", options, options, s.show)
	})
	body := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(field, 1, 0, true)
	s.ui.show("Open bundle YAML", "Enter Open   Esc Stack", body, field, s.show)
}

func (s *tuiStack) chooseProfile() {
	if len(s.profiles) == 0 {
		s.ui.status.SetText("Open a bundle with profiles to select one.")
		return
	}
	list := tview.NewList().ShowSecondaryText(false)
	list.AddItem("Base settings", "", 0, func() {
		s.profile = ""
		s.show()
	})
	for _, name := range slices.Sorted(maps.Keys(s.profiles)) {
		list.AddItem(name, "", 0, func() {
			s.profile = name
			s.show()
		})
		if name == s.profile {
			list.SetCurrentItem(list.GetItemCount() - 1)
		}
	}
	s.ui.show("Stack · Preview and apply profile", "Enter Select   Esc Cancel", list, list, s.show)
	s.ui.status.SetText("Edits change base settings. Saved YAML retains all profiles.")
}
