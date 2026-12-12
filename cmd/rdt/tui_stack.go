package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"rdt/internal/add"
	"rdt/internal/preset"
	"rdt/internal/teamcatalog"
)

type tuiStackDraft struct {
	requests []add.PresetRequest
	profiles add.BundleProfiles
	profile  string
	named    bool
	cursor   int
}

type tuiStack struct {
	*tuiStackDraft
	ui   *serviceTUI
	dir  string
	back func()
}

func (ui *serviceTUI) openStack(dir string, back func()) {
	if ui.stacks == nil {
		ui.stacks = make(map[string]*tuiStackDraft)
	}
	if ui.stacks[dir] == nil {
		ui.stacks[dir] = new(tuiStackDraft)
	}
	stack := &tuiStack{tuiStackDraft: ui.stacks[dir], ui: ui, dir: dir, back: back}
	stack.show()
}

func (s *tuiStack) show() {
	list := tview.NewList().ShowSecondaryText(false)
	for i, request := range s.requests {
		label := request.ID
		if request.Name != "" {
			label = request.Name + " (" + request.ID + ")"
		}
		list.AddItem(fmt.Sprintf("%d. %s", i+1, label), "", 0, func() { s.edit(i, request) })
	}
	list.AddItem("Add preset", "", 0, s.pick)
	version := "v1"
	if s.named {
		version = "v2 · Named instances"
	}
	list.AddItem("Change bundle format", "", 0, s.toggleFormat)
	list.AddItem("Preview stack", "", 0, s.preview)
	list.AddItem("Save bundle YAML", "", 0, s.export)
	list.AddItem("Compose files", "", 0, func() { s.ui.chooseComposeFiles(s.show) })
	list.AddItem("Open bundle YAML", "", 0, s.openBundle)
	keys := "o Open   u/d Reorder   Del Remove"
	if len(s.profiles) > 0 {
		label := "Base settings"
		if s.profile != "" {
			label = s.profile
		}
		list.AddItem("Preview profile: "+label, "", 0, s.chooseProfile)
		keys += "   P Profile"
		version += " · " + label
	}
	if s.named {
		list.AddItem("Show dependencies", "", 0, s.dependencies)
		keys += "   g Dependencies"
	}
	if (s.dir == "" || s.named) && len(s.requests) > 0 {
		list.AddItem("Suggested companions", "", 0, s.suggest)
		keys += "   r Suggest"
	}
	list.SetCurrentItem(min(s.cursor, list.GetItemCount()-1))
	list.SetChangedFunc(func(index int, _, _ string, _ rune) { s.cursor = index })
	list.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyDelete || event.Key() == tcell.KeyBackspace2 {
			if s.cursor < len(s.requests) {
				for _, targets := range s.profiles {
					delete(targets, s.requests[s.cursor].Name)
				}
				s.requests = slices.Delete(s.requests, s.cursor, s.cursor+1)
				if len(s.requests) == 0 {
					s.profiles, s.profile = nil, ""
				}
				s.show()
			}
			return nil
		}
		if event.Key() == tcell.KeyRune {
			switch event.Rune() {
			case 'r':
				s.suggest()
			case 'o':
				s.openBundle()
			case 'P':
				s.chooseProfile()
			case 'a':
				s.pick()
			case 'u':
				s.move(-1)
			case 'd':
				s.move(1)
			case 'g':
				if s.named {
					s.dependencies()
				}
			case 'p':
				s.preview()
			case 'w':
				s.export()
			case 'n':
				s.toggleFormat()
			default:
				return event
			}
			return nil
		}
		return event
	})
	s.ui.show("Stack builder · "+version, keys+"\nEnter Select   Esc Back", list, list, s.back)
}

func (s *tuiStack) move(delta int) {
	next := s.cursor + delta
	if s.cursor >= len(s.requests) || next < 0 || next >= len(s.requests) {
		return
	}
	s.requests[s.cursor], s.requests[next] = s.requests[next], s.requests[s.cursor]
	s.cursor = next
	s.show()
}

func (s *tuiStack) toggleFormat() {
	switch {
	case len(s.requests) != 0:
		s.ui.status.SetText("Choose the bundle format before adding presets.")
	default:
		if !s.named && s.dir != "" {
			catalog, err := preset.Instances(s.dir)
			if err != nil {
				s.ui.status.SetText(err.Error())
				return
			}
			if len(catalog.IDs()) == 0 {
				s.ui.status.SetText("No presets in this catalog declare named instances.")
				return
			}
		}
		s.named = !s.named
		s.cursor = 0
		s.show()
	}
}

func (s *tuiStack) pick() {
	var ids []string
	if s.named {
		catalog, err := preset.Instances(s.dir)
		if err != nil {
			s.ui.status.SetText(err.Error())
			return
		}
		ids = catalog.IDs()
	} else {
		var err error
		ids, err = teamcatalog.PresetIDs(s.dir)
		if err != nil {
			s.ui.status.SetText(err.Error())
			return
		}
		ids = slices.DeleteFunc(ids, func(id string) bool {
			return slices.ContainsFunc(s.requests, func(request add.PresetRequest) bool { return request.ID == id })
		})
	}
	list := tview.NewList().ShowSecondaryText(false)
	search := tview.NewInputField().SetLabel("Search ID: ")
	filter := func(query string) {
		list.Clear()
		for _, id := range ids {
			if strings.Contains(id, strings.ToLower(query)) {
				list.AddItem(id, "", 0, nil)
			}
		}
	}
	filter("")
	search.SetChangedFunc(filter)
	search.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyUp, tcell.KeyDown, tcell.KeyEnter:
			list.InputHandler()(event, nil)
			return nil
		}
		return event
	})
	list.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyRune && event.Rune() == '/' {
			s.ui.app.SetFocus(search)
			return nil
		}
		return event
	})
	list.SetSelectedFunc(func(_ int, id, _ string, _ rune) {
		request := add.PresetRequest{ID: id}
		if s.named {
			request.Name = s.availableName(id)
		}
		s.edit(len(s.requests), request)
	})
	body := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(search, 1, 0, false).AddItem(list, 0, 1, true)
	s.ui.show("Stack · Add preset", "/ Search   Enter Select\nEsc Stack", body, list, s.show)
	if len(ids) == 0 {
		s.ui.status.SetText("No additional presets in this catalog.")
	}
}

func (s *tuiStack) availableName(id string) string {
	name := id
	for suffix := 2; slices.ContainsFunc(s.requests, func(request add.PresetRequest) bool { return request.Name == name }); suffix++ {
		name = fmt.Sprintf("%s-%d", id, suffix)
	}
	return name
}

func (s *tuiStack) preview() {
	if len(s.requests) == 0 {
		s.ui.status.SetText("Add at least one preset to preview the stack.")
		return
	}
	if s.ui.needsTarget {
		s.ui.chooseComposeFiles(s.show)
		return
	}
	paths := s.ui.paths
	requests, err := s.profiles.Select(s.requests, s.profile)
	if err == nil {
		requests, err = resolveCatalogRequests(s.dir, requests)
	}
	if err != nil {
		s.message("Stack · Preview failed", err.Error(), s.show)
		return
	}
	plan, err := s.ui.awaitPreview(func(confirm func(add.ChangeResult) (bool, error)) (add.ChangeResult, error) {
		return add.RunBundleConfirmed(paths, s.dir, requests, confirm)
	})
	if err != nil {
		s.message("Stack · Preview failed", err.Error(), s.show)
		return
	}
	title := "Stack · Preview"
	if s.profile != "" {
		title += " · " + s.profile
	}
	s.ui.showChangePreview(title, plan, "Stack", func() { s.apply(paths) }, s.show)
}

func (s *tuiStack) apply(paths add.ComposeFiles) {
	result := s.ui.finishPreview(true)
	if result.change.Status != add.Applied {
		if result.err != nil {
			s.message("Stack · Apply failed", result.err.Error()+"\nBuild a new preview to retry.", s.show)
		}
		return
	}
	s.ui.appliedPaths = append(s.ui.appliedPaths, paths.Output)
	finish := func() {
		s.show()
		if len(s.requests) == 1 {
			s.ui.status.SetText("Applied 1 preset.")
		} else {
			s.ui.status.SetText(fmt.Sprintf("Applied %d presets.", len(s.requests)))
		}
	}
	if result.err != nil {
		s.ui.partialErr = errors.Join(s.ui.partialErr, result.err)
		s.message("Stack · Partial apply", "Changes applied with an error. Review the project before applying again.\n"+result.err.Error(), s.show)
		return
	}
	if result.change.PostAdd != "" {
		s.message("Stack · Next steps", result.change.PostAdd, finish)
		return
	}
	finish()
}

func (s *tuiStack) message(title, text string, back func()) {
	view := tview.NewTextView().SetText(text)
	s.ui.showWithTarget(title, "↑/↓ Scroll   Esc Stack", view, view, back)
}

// Show draft references even when the bundle is incomplete and cannot be rendered.
func (s *tuiStack) dependencies() {
	if len(s.requests) == 0 {
		s.ui.status.SetText("Add a named preset to inspect dependencies.")
		return
	}
	catalog, err := preset.Instances(s.dir)
	if err != nil {
		s.ui.status.SetText(err.Error())
		return
	}
	ids := make(map[string]string, len(s.requests))
	for _, request := range s.requests {
		ids[request.Name] = request.ID
	}
	list := tview.NewList()
	problems := 0
	for i, request := range s.requests {
		edge, valid := stackReference(request, ids, catalog.Lookup(request.ID))
		label := request.Name + " (" + request.ID + ")"
		if !valid {
			label = "! " + label
			problems++
		}
		list.AddItem(label, edge, 0, func() {
			s.cursor = i
			s.edit(i, request)
		})
	}
	if s.cursor < len(s.requests) {
		list.SetCurrentItem(s.cursor)
	}
	s.ui.show("Stack · Dependencies", "Enter Edit preset   Esc Stack", list, list, s.show)
	s.ui.status.SetText(fmt.Sprintf("Instances: %d · Unresolved: %d", len(s.requests), problems))
}

func stackReference(request add.PresetRequest, ids map[string]string, info preset.InstanceInfo) (string, bool) {
	if info.Storage == "" {
		return "Unavailable in this catalog", false
	}
	key, providers, required := info.Reference.Parameter, info.Reference.Providers, info.Reference.Required
	if key == "" {
		return "No outgoing references", true
	}
	target := request.References[key]
	expected := strings.Join(providers, " or ")
	edge := key + " → " + target
	switch {
	case target == "" && !required:
		return key + " (optional, unlinked)", true
	case target == "":
		return edge + "required: " + expected, false
	case ids[target] == "":
		return edge + " (missing)", false
	case !slices.Contains(providers, ids[target]):
		return edge + " (expected " + expected + ")", false
	default:
		return edge + " (" + ids[target] + ")", true
	}
}
