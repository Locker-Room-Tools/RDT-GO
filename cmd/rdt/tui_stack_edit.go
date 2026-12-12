package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"rdt/internal/add"
	"rdt/internal/preset"
)

func (s *tuiStack) edit(index int, request add.PresetRequest) {
	loaded, err := loadCatalogPreset(request.ID, s.dir)
	if err != nil {
		s.ui.status.SetText(err.Error())
		return
	}
	parameters, err := loaded.Describe()
	if err != nil {
		loaded.Close()
		s.ui.status.SetText(err.Error())
		return
	}
	s.ui.loaded = loaded
	back := func() {
		s.ui.closePreset()
		s.show()
	}
	form := tview.NewForm().SetItemPadding(0)
	var nameField, referenceField *tview.InputField
	reference, providers, required := add.BundleInstanceReference(request.ID)
	provider := strings.Join(providers, " or ")
	if s.named {
		nameField = tview.NewInputField().SetLabel("Instance name").SetText(request.Name)
		form.AddFormItem(nameField)
		if reference != "" {
			label := provider + " instance"
			if required {
				label += " *"
			}
			referenceField = tview.NewInputField().SetLabel(label).SetText(request.References[reference])
			form.AddFormItem(referenceField)
			parameters = slices.DeleteFunc(parameters, func(parameter preset.ParameterInfo) bool {
				return parameter.Name == reference || reference == "db_host" && parameter.Name == "db_port"
			})
		}
	}
	fieldsStart := form.GetFormItemCount()
	for _, parameter := range parameters {
		value, supplied := request.Overrides[parameter.Name]
		form.AddFormItem(presetParameterField(parameter, value, supplied))
	}
	save := func() {
		showProblem := func(index int, message string) {
			s.ui.status.SetText(message)
			s.ui.app.SetFocus(form.SetFocus(index))
		}
		configured := add.PresetRequest{ID: request.ID, Overrides: make(map[string]any)}
		if nameField != nil {
			configured.Name = nameField.GetText()
			if !preset.ValidInstanceName(configured.Name) {
				showProblem(0, "Use a lowercase instance name of up to 63 characters.")
				return
			}
			for i, other := range s.requests {
				if i != index && other.Name == configured.Name {
					showProblem(0, fmt.Sprintf("Instance %q already exists.", configured.Name))
					return
				}
			}
		}
		if referenceField != nil && referenceField.GetText() != "" {
			target := referenceField.GetText()
			if !preset.ValidInstanceName(target) {
				showProblem(1, "Enter a valid instance name for the reference.")
				return
			}
			configured.References = map[string]string{reference: target}
		}
		for i, parameter := range parameters {
			field := fieldsStart + i
			answer, supplied, problem := presetParameterAnswer(loaded, parameter, form.GetFormItem(field))
			if problem != "" {
				showProblem(field, problem)
				return
			}
			if supplied && stackParameterChanged(parameter, answer) {
				configured.Overrides[parameter.Name] = answer
			}
		}
		s.saveEntry(index, configured)
		back()
	}
	form.AddButton("Save", save)
	form.AddButton("Cancel", back)
	s.ui.show("Stack · "+request.ID+" parameters", "Tab Move   Space Toggle\nF4 Save   Esc Cancel", form, form, back)
	capture := s.ui.app.GetInputCapture()
	s.ui.app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyF4 {
			save()
			return nil
		}
		return capture(event)
	})
	if referenceField != nil {
		var choices []string
		for _, other := range s.requests {
			if slices.Contains(providers, other.ID) {
				choices = append(choices, other.Name)
			}
		}
		if len(choices) > 0 {
			s.ui.status.SetText("Compatible instances: " + strings.Join(choices, ", "))
		} else {
			s.ui.status.SetText("Reference a " + provider + " instance by name.")
		}
	}
}

func stackParameterChanged(parameter preset.ParameterInfo, answer preset.TextValue) bool {
	if parameter.Secret || parameter.Required {
		return true
	}
	if parameter.HasDefault {
		return string(answer) != fmt.Sprint(parameter.Default)
	}
	return answer != "" && (parameter.Type != "boolean" || answer != "false")
}

func (s *tuiStack) saveEntry(index int, updated add.PresetRequest) {
	s.cursor = index
	if index == len(s.requests) {
		s.requests = append(s.requests, updated)
		return
	}
	oldName := s.requests[index].Name
	s.requests[index] = updated
	if oldName == "" || oldName == updated.Name {
		return
	}
	for _, entry := range s.requests {
		for parameter, target := range entry.References {
			if target == oldName {
				entry.References[parameter] = updated.Name
			}
		}
	}
}
