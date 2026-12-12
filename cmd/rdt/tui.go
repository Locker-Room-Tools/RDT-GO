package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"golang.org/x/term"

	"rdt/internal/add"
	"rdt/internal/preset"
	"rdt/internal/teamcatalog"
)

func isTerminal(stream any) bool {
	file, ok := stream.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

type serviceTUI struct {
	app          *tview.Application
	vimKeys      bool
	needsTarget  bool
	paths        add.ComposeFiles
	status       *tview.TextView
	loaded       *preset.Loaded
	confirm      func(bool) tuiResult
	stacks       map[string]*tuiStackDraft
	appliedPaths []string
	partialErr   error
}

type tuiResult struct {
	change add.ChangeResult
	err    error
}

func (ui *serviceTUI) run(out io.Writer) error {
	if ui.app == nil {
		ui.app = tview.NewApplication()
	}
	ui.app.EnablePaste(true)
	ui.vimKeys = os.Getenv("RDT_VIM_KEYS") == "1"
	target, targetErr := defaultTarget()
	if targetErr != nil {
		target = defaultComposePath
	}
	ui.needsTarget = targetErr != nil
	path, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	ui.paths = add.ComposeFiles{Output: path}
	if err := ui.openCatalog(""); err != nil {
		return err
	}
	defer ui.closePreset()
	defer ui.finishPreview(false)
	runErr := ui.app.Run()
	for _, path := range ui.appliedPaths {
		if _, err := fmt.Fprintln(out, "Applied changes to", path); err != nil {
			return errors.Join(ui.partialErr, runErr, err)
		}
	}
	return errors.Join(ui.partialErr, runErr)
}

func (ui *serviceTUI) show(title, keys string, body, focus tview.Primitive, back func()) *tview.Flex {
	target := ui.paths.Output
	if ui.needsTarget {
		target = "Select a Compose file before preview"
	}
	header := tview.NewTextView().SetText(title + "\nCompose: " + target)
	ui.status = tview.NewTextView()
	footer := tview.NewTextView().SetText(keys)
	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(header, 3, 0, false).
		AddItem(body, 0, 1, true).
		AddItem(ui.status, 2, 0, false).
		AddItem(footer, 2, 0, false)
	ui.app.SetRoot(layout, true).SetFocus(focus)
	ui.app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape {
			back()
			return nil
		}
		return ui.navigationKey(event)
	})
	return layout
}

func (ui *serviceTUI) navigationKey(event *tcell.EventKey) *tcell.EventKey {
	if event.Key() != tcell.KeyRune {
		return event
	}
	var key tcell.Key
	switch event.Rune() {
	case 'h':
		key = tcell.KeyLeft
	case 'j':
		key = tcell.KeyDown
	case 'k':
		key = tcell.KeyUp
	case 'l':
		key = tcell.KeyRight
	default:
		return event
	}

	enabled := ui.vimKeys && event.Modifiers() == tcell.ModNone
	switch ui.app.GetFocus().(type) {
	case *tview.List:
		if !enabled {
			return event
		}
	case *tview.TextView:
		if !enabled {
			// tview also handles hjkl directly in text views.
			return nil
		}
	default:
		return event
	}
	return tcell.NewEventKey(key, 0, tcell.ModNone)
}

func (ui *serviceTUI) showWithTarget(title, keys string, body, focus tview.Primitive, back func()) {
	layout := ui.show(title, keys+"   F2 Target", body, focus, back)
	screenCapture := ui.app.GetInputCapture()
	ui.app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() != tcell.KeyF2 {
			return screenCapture(event)
		}
		previousFocus, previousCapture := ui.app.GetFocus(), ui.app.GetInputCapture()
		path := tview.NewTextView().SetWordWrap(false).SetText(fmt.Sprintf("%q", ui.paths.Output))
		path.SetDoneFunc(func(key tcell.Key) {
			if key == tcell.KeyEscape {
				ui.app.SetRoot(layout, true).SetFocus(previousFocus).SetInputCapture(previousCapture)
			}
		})
		inspection := tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(tview.NewTextView().SetText("Compose target"), 1, 0, false).
			AddItem(path, 0, 1, true).
			AddItem(tview.NewTextView().SetText("↑/↓ Scroll   Esc Back"), 1, 0, false)
		ui.app.SetRoot(inspection, true).SetInputCapture(ui.navigationKey)
		return nil
	})
}

func (ui *serviceTUI) openCatalog(dir string) error {
	ids, err := teamcatalog.PresetIDs(dir)
	if err != nil {
		return err
	}
	list := tview.NewList().ShowSecondaryText(false)
	title := "Presets · Built-in"
	if dir != "" {
		title = "Presets · " + dir
	} else if slices.ContainsFunc(ids, func(id string) bool { return strings.Contains(id, "/") }) {
		title = "Presets · Built-in and registered catalogs"
	}
	search := tview.NewInputField().SetLabel("Search ID: ")
	body := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(search, 1, 0, true).
		AddItem(list, 0, 1, false)
	filter := func(query string) {
		query = strings.ToLower(query)
		list.Clear()
		for _, id := range ids {
			if strings.Contains(strings.ToLower(id), query) {
				list.AddItem(id, "", 0, nil)
			}
		}
	}
	filter("")
	updateStatus := func() {
		switch {
		case len(ids) == 0:
			ui.status.SetText("No presets found.")
		case list.GetItemCount() == 0:
			ui.status.SetText("No matching presets.")
		default:
			ui.status.SetText("")
		}
	}
	const navigation = "↑/↓ Select   Enter Open   s Stack   Ctrl+O Catalog directory   Ctrl+R Remove service"
	searching := false
	var show func()
	show = func() {
		if searching {
			ui.show(title, navigation+"   Esc Close search", body, search, func() {
				searching = false
				search.SetText("")
				show()
			})
		} else {
			ui.show(title, navigation+"   H History   / Search   Esc Exit", list, list, ui.app.Stop)
		}
		updateStatus()
	}
	list.SetSelectedFunc(func(_ int, id, _ string, _ rune) { ui.openPreset(id, dir, show) })
	list.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if !searching && event.Key() == tcell.KeyRune && event.Rune() == 's' {
			ui.openStack(dir, show)
			return nil
		}
		if event.Key() == tcell.KeyCtrlR {
			ui.openRemovalPicker(show)
			return nil
		}
		if event.Key() == tcell.KeyCtrlO {
			ui.chooseCatalog(dir, show)
			return nil
		}
		if !searching && event.Key() == tcell.KeyRune && event.Rune() == 'H' {
			ui.openProjectHistory(show)
			return nil
		}
		if !searching && event.Key() == tcell.KeyRune && event.Rune() == '/' {
			searching = true
			show()
			return nil
		}
		return event
	})
	search.SetChangedFunc(func(query string) {
		filter(query)
		updateStatus()
	})
	search.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyUp, tcell.KeyDown, tcell.KeyEnter, tcell.KeyCtrlO, tcell.KeyCtrlR:
			list.InputHandler()(event, nil)
			return nil
		}
		return event
	})
	show()
	return nil
}

func (ui *serviceTUI) chooseCatalog(dir string, back func()) {
	field := tview.NewInputField().SetLabel("Directory ").SetText(dir)
	field.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			if err := ui.openCatalog(field.GetText()); err != nil {
				ui.status.SetText(err.Error())
			}
		}
	})
	body := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(field, 1, 0, true)
	ui.show("Catalog directory (blank for default catalogs)", "Enter Open catalog   Esc Back", body, field, back)
}

func (ui *serviceTUI) closePreset() {
	if ui.loaded != nil {
		ui.loaded.Close()
		ui.loaded = nil
	}
}

func (ui *serviceTUI) openPreset(id, dir string, back func()) {
	loaded, err := loadCatalogPreset(id, dir)
	if err != nil {
		ui.status.SetText(err.Error())
		return
	}
	parameters, err := loaded.Describe()
	if err != nil {
		loaded.Close()
		ui.status.SetText(err.Error())
		return
	}
	ui.loaded = loaded

	form := tview.NewForm().SetItemPadding(0)
	var options add.Options
	var prometheusField *tview.InputField
	var prometheusIndex int
	var prometheusDefault string

	var requireURL bool
	var mappedPaths add.ComposeFiles
	var explicitURL bool
	var showForm func()
	var submit func(bool)
	showForm = func() {
		if prometheusField != nil && !ui.needsTarget && mappedPaths != ui.paths {
			mappedPaths = ui.paths
			urls, err := add.PrometheusURLs(ui.paths)

			requireURL = errors.Is(err, add.ErrIncompleteDiscovery)
			suggestion, placeholder := prometheusDefault, ""
			switch {
			case requireURL:
				suggestion, placeholder = "", "Discovery incomplete. Enter a URL"
			case len(urls) == 1:
				suggestion = urls[0]
			case len(urls) > 1:
				suggestion, placeholder = "", "Enter a URL or choose a service in Preview"
			}
			prometheusField.SetPlaceholder(placeholder)
			if !explicitURL {
				prometheusField.SetText(suggestion)
				explicitURL = false
			}
		}
		ui.showWithTarget(id+" · Parameters", "F3 Advanced   Tab Move   Space Toggle   Enter Select   Esc Catalog", form, form, func() {
			ui.closePreset()
			back()
		})
		capture := ui.app.GetInputCapture()
		ui.app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
			if event.Key() == tcell.KeyF3 {
				submit(true)
				return nil
			}
			return capture(event)
		})
	}
	for i, p := range parameters {
		item := presetParameterField(p, nil, false)
		if field, ok := item.(*tview.InputField); ok && id == "grafana" && dir == "" && p.Name == "prometheus_url" {
			prometheusField, prometheusIndex, prometheusDefault = field, i, field.GetText()
			field.SetChangedFunc(func(string) { explicitURL = true })
		}
		form.AddFormItem(item)
	}
	submit = func(advanced bool) {
		if ui.needsTarget {
			ui.chooseComposeFiles(showForm)
			return
		}
		if requireURL && strings.TrimSpace(prometheusField.GetText()) == "" {
			ui.status.SetText(prometheusURLRequired)
			ui.app.SetFocus(form.SetFocus(prometheusIndex))
			return
		}
		overrides := make(map[string]any, len(parameters))
		for i, p := range parameters {
			answer, supplied, problem := presetParameterAnswer(loaded, p, form.GetFormItem(i))
			if problem != "" {
				ui.status.SetText(problem)
				ui.app.SetFocus(form.SetFocus(i))
				return
			}
			if supplied {
				overrides[p.Name] = answer
			}
		}
		if advanced {
			ui.advanced(overrides, &options, showForm)
			return
		}
		if !loaded.IsBuiltin() {
			ui.preview(id, overrides, options, showForm, back)
			return
		}
		ui.chooseNetwork(id, showForm, func(network string) {
			options.Network = network
			preview := func() { ui.preview(id, overrides, options, showForm, back) }
			if prometheusField != nil && !explicitURL {
				urls, err := add.Suggestions(ui.paths, id, "prometheus_url", network)
				if errors.Is(err, add.ErrIncompleteDiscovery) {
					showForm()
					ui.status.SetText(prometheusURLRequired)
					return
				}
				if err == nil && !slices.Contains(urls, prometheusField.GetText()) {
					switch len(urls) {
					case 0:
						overrides["prometheus_url"] = preset.TextValue(prometheusDefault)
					case 1:
						overrides["prometheus_url"] = preset.TextValue(urls[0])
					default:
						ui.choosePrometheusURL(urls, func(url string) {
							if url != "" {
								prometheusField.SetText(url)
								explicitURL = false
							}
							showForm()
							ui.app.SetFocus(form.SetFocus(prometheusIndex))
						}, showForm)
						return
					}
				}
			}
			if prometheusField != nil {
				preview()
				return
			}
			ui.chooseBackend(parameters, overrides, network, preview, showForm)
		})
	}
	form.AddButton("Preview", func() { submit(false) })
	if add.SupportsDataMount(loaded) {
		form.AddButton("Data mount", nil)
		button := form.GetButton(form.GetButtonCount() - 1)
		button.SetSelectedFunc(func() {
			ui.chooseDataMount(id, options.Mount, func(selection add.DataMount) {
				options.Mount = selection
				label := "Data mount"
				if selection.Kind != "" {
					label += " (" + string(selection.Kind) + ")"
				}
				button.SetLabel(label)
				showForm()
			}, showForm)
		})
	}
	form.AddButton("Compose files", func() { ui.chooseComposeFiles(showForm) })
	showForm()
}

func (ui *serviceTUI) choosePrometheusURL(urls []string, choose func(string), back func()) {
	list := tview.NewList().ShowSecondaryText(false)
	list.AddItem("Enter a custom URL", "", 0, func() { choose("") })
	for _, url := range urls {
		list.AddItem(url, "", 0, func() { choose(url) })
	}
	ui.show("Choose a Prometheus service", "↑/↓ Select   Enter Confirm   Esc Back", list, list, back)
}

func (ui *serviceTUI) chooseComposeFiles(back func()) {
	defaultOutput, err := filepath.Abs(defaultComposePath)
	if err != nil {
		ui.status.SetText(err.Error())
		return
	}
	output := tview.NewInputField().SetLabel("Write to").SetPlaceholder(defaultComposePath)
	if ui.paths.Output != defaultOutput || ui.paths.Base != "" {
		output.SetText(ui.paths.Output)
	}
	base := tview.NewInputField().SetLabel("Base (optional)").SetText(ui.paths.Base)
	form := tview.NewForm().SetItemPadding(0).AddFormItem(output).AddFormItem(base)
	form.AddButton("Save", func() {
		paths := add.ComposeFiles{Output: output.GetText(), Base: base.GetText()}
		outputSet := paths.Output != ""
		if !outputSet {
			paths.Output, err = defaultTarget()
			if err != nil {
				ui.status.SetText(err.Error())
				return
			}
		}
		if err := validateComposePaths(paths, paths.Base != "", outputSet); err != nil {
			ui.status.SetText(err.Error())
			return
		}
		path, err := filepath.Abs(paths.Output)
		if err != nil {
			ui.status.SetText(err.Error())
			return
		}
		paths.Output = path
		ui.needsTarget = false
		ui.paths = paths
		back()
	})
	ui.show("Compose files", "Tab/Shift+Tab Move   Enter Select   Esc Cancel", form, form, back)
}

func (ui *serviceTUI) chooseDataMount(id string, current add.DataMount, choose func(add.DataMount), back func()) {
	list := tview.NewList().ShowSecondaryText(false)
	showList := func() {
		ui.showWithTarget(id+" · Data mount", "↑/↓ Select   Enter Confirm   Esc Edit parameters", list, list, back)
	}
	editSource := func(kind add.MountKind, label string) {
		field := tview.NewInputField().SetLabel(label)
		if current.Kind == kind {
			field.SetText(current.Source)
		}
		form := tview.NewForm().SetItemPadding(0).AddFormItem(field)
		form.AddButton("Save", func() { choose(add.DataMount{Kind: kind, Source: field.GetText()}) })
		ui.showWithTarget(id+" · Data mount", "Tab Move   Enter Select   Esc Back", form, form, showList)
	}
	list.AddItem("Preset default", "", 0, func() { choose(add.DataMount{}) })
	list.AddItem("Named volume", "", 0, func() { editSource(add.VolumeMount, "Compose volume key (existing or new)") })
	list.AddItem("Bind mount", "", 0, func() { editSource(add.BindMount, "Host path") })
	switch current.Kind {
	case add.VolumeMount:
		list.SetCurrentItem(1)
	case add.BindMount:
		list.SetCurrentItem(2)
	}
	showList()
}

func (ui *serviceTUI) chooseNetwork(id string, showForm func(), choose func(string)) {
	networks, err := add.DeclaredNetworks(ui.paths)
	if err != nil {
		ui.status.SetText(err.Error())
		return
	}
	if len(networks) == 0 {
		choose("")
		return
	}
	list := tview.NewList().ShowSecondaryText(false)
	const defaultLabel = "Preset default"
	list.AddItem(defaultLabel, "", 0, nil)
	for _, name := range networks {
		label := networkLabel(name)
		if label == defaultLabel {
			label = fmt.Sprintf("%q", name)
		}
		list.AddItem(tview.Escape(label), "", 0, nil)
	}
	list.SetSelectedFunc(func(index int, _, _ string, _ rune) {
		network := ""
		if index > 0 {
			network = networks[index-1]
		}
		choose(network)
	})
	ui.showWithTarget(id+" · Network", "↑/↓ Select   Enter Preview   Esc Edit parameters", list, list, showForm)
}

func (ui *serviceTUI) preview(id string, overrides map[string]any, options add.Options, showForm, showCatalog func()) {
	plan, err := ui.awaitPreview(func(confirm func(add.ChangeResult) (bool, error)) (add.ChangeResult, error) {
		return add.RunConfirmed(ui.paths, ui.loaded, overrides, options, confirm)
	})
	if err != nil {
		var conflict *add.PortConflict
		if errors.As(err, &conflict) {
			ui.choosePort(id, conflict, func(port uint16) {
				options.PortChoice = &port
				ui.preview(id, overrides, options, showForm, showCatalog)
			}, showForm)
		} else {
			ui.status.SetText(err.Error())
		}
		return
	}

	apply := func() {
		result := ui.finishPreview(true)
		if result.err != nil && result.change.Status != add.Applied {
			details := tview.NewTextView().SetText(fmt.Sprintf("%v\nBuild a new preview to retry.", result.err))
			ui.showWithTarget(id+" · Apply failed", "↑/↓ Scroll   Esc Parameters", details, details, showForm)
			return
		}
		ui.appliedPaths = append(ui.appliedPaths, ui.paths.Output)
		ui.closePreset()
		if result.err != nil {
			ui.partialErr = errors.Join(ui.partialErr, result.err)
			details := tview.NewTextView().SetText(fmt.Sprintf("Changes applied with an error. Review the project before applying again.\n%v", result.err))
			ui.showWithTarget(id+" · Partial apply", "↑/↓ Scroll   Esc Catalog", details, details, showCatalog)
			return
		}
		returnToCatalog := func() {
			showCatalog()
			message := "Applied " + id + "."
			if slices.ContainsFunc(result.change.Ports, func(port add.PortMapping) bool { return port.Previous != 0 }) {
				message += " " + strings.TrimSpace(portReport(result.change))
			}
			ui.status.SetText(message)
		}
		if result.change.PostAdd != "" {
			steps := tview.NewTextView().SetText(result.change.PostAdd)
			ui.showWithTarget(id+" · Next steps", "↑/↓ Scroll   Esc Catalog", steps, steps, returnToCatalog)
			return
		}
		returnToCatalog()
	}
	title := id + " · Preview"
	if plan.Network != "" {
		title += fmt.Sprintf("\nNetwork %q", plan.Network)
	}
	ui.showChangePreview(title, plan, "Edit parameters", apply, showForm)
}

func (ui *serviceTUI) awaitPreview(run func(func(add.ChangeResult) (bool, error)) (add.ChangeResult, error)) (add.ChangeResult, error) {
	// Retain the planner's project snapshot while the diff is on screen.
	plans := make(chan add.ChangeResult)
	decisions := make(chan bool)
	done := make(chan tuiResult)
	go func() {
		change, err := run(func(plan add.ChangeResult) (bool, error) {
			plans <- plan
			return <-decisions, nil
		})
		done <- tuiResult{change, err}
	}()
	select {
	case result := <-done:
		return result.change, result.err
	case plan := <-plans:
		ui.confirm = func(apply bool) tuiResult {
			decisions <- apply
			return <-done
		}
		return plan, nil
	}
}

func (ui *serviceTUI) showChangePreview(title string, plan add.ChangeResult, backLabel string, onApply, back func()) {
	preview := portReport(plan) + plan.Diff
	if plan.DataMount != nil {
		preview = dataMountLabel(*plan.DataMount) + "\n" + preview
	}
	diff := newDiffView(preview)
	apply := tview.NewButton("Apply").SetSelectedFunc(onApply)
	diff.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyTab || key == tcell.KeyBacktab {
			ui.app.SetFocus(apply)
		}
	})
	apply.SetExitFunc(func(tcell.Key) { ui.app.SetFocus(diff) })
	button := tview.NewFlex().AddItem(apply, 10, 0, false)
	body := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(diff, 0, 1, true).AddItem(button, 1, 0, false)
	show := func() {
		ui.showWithTarget(title, "f Files   ↑/↓ Scroll   Tab Focus Apply   Enter Select   Esc "+backLabel, body, diff, func() {
			ui.finishPreview(false)
			back()
		})
	}
	diff.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyRune {
			if event.Rune() == 'f' {
				ui.previewFiles(plan, show)
			}
			return nil
		}
		return event
	})
	show()
}

func (ui *serviceTUI) previewFiles(plan add.ChangeResult, back func()) {
	list := tview.NewList().ShowSecondaryText(false).SetUseStyleTags(false, false)
	show := func() {
		ui.showWithTarget("Preview · Files", "Enter View diff   Esc Full preview", list, list, back)
	}
	for i, file := range plan.Files {
		label := fmt.Sprintf("%s  %q", file.Action, file.Path)
		list.AddItem(label, "", 0, func() {
			view := newDiffView(plan.FileDiffs[i])
			ui.showWithTarget("Preview · File diff", "↑/↓ Scroll   Esc Files", view, view, show)
		})
	}
	show()
}

func newDiffView(diff string) *tview.TextView {
	var styled strings.Builder
	remaining := 0
	for line := range strings.SplitAfterSeq(diff, "\n") {
		if line == "" {
			break
		}
		tag := "[-]"
		switch {
		case strings.HasPrefix(line, "@@ "):
			var start, oldCount, newCount int
			// The preview generator always includes both counts.
			fmt.Sscanf(line, "@@ -%d,%d +%d,%d @@", &start, &oldCount, &start, &newCount)
			remaining = oldCount + newCount
			tag = "[yellow]"
		case remaining == 0 && (strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ")):
			tag = "[aqua]"
		case remaining > 0 && line[0] == '+':
			remaining--
			tag = "[lime]"
		case remaining > 0 && line[0] == '-':
			remaining--
			tag = "[red]"
		case remaining > 0 && line[0] == ' ':
			remaining -= 2
		}
		styled.WriteString(tag)
		// A no-op style tag after each literal '[' prevents even URL tags from parsing.
		styled.WriteString(strings.ReplaceAll(line, "[", "[[:::]"))
	}
	return tview.NewTextView().SetDynamicColors(true).SetText(styled.String())
}

func (ui *serviceTUI) finishPreview(apply bool) tuiResult {
	if ui.confirm == nil {
		return tuiResult{}
	}
	result := ui.confirm(apply)
	ui.confirm = nil
	return result
}

func (ui *serviceTUI) chooseBackend(params []preset.ParameterInfo, answers map[string]any, network string, preview, back func()) {
	for i, p := range params {
		if otherOutputSelected(ui.loaded.ID(), p.Name, answers) {
			continue
		}
		if current := answers[p.Name]; current != nil && fmt.Sprint(current) != "" && fmt.Sprint(current) != fmt.Sprint(p.Default) {
			continue
		}
		choices, err := add.Suggestions(ui.paths, ui.loaded.ID(), p.Name, network)
		if err == nil && len(choices) == 0 {
			continue
		}
		next := func() { ui.chooseBackend(params[i+1:], answers, network, preview, back) }
		list := tview.NewList().ShowSecondaryText(false)
		list.AddItem("Keep current value", "", 0, next)
		list.AddItem("Enter manually", "", 0, back)
		for _, value := range choices {
			list.AddItem(value, "", 0, func() { answers[p.Name] = preset.TextValue(value); next() })
		}
		ui.showWithTarget("Choose "+p.Name, "Enter Select   Esc Edit parameters", list, list, back)
		if err != nil {
			ui.status.SetText(err.Error())
		}
		return
	}
	preview()
}
