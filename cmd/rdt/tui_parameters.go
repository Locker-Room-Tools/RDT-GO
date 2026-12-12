package main

import (
	"fmt"

	"github.com/rivo/tview"

	"rdt/internal/preset"
)

func presetParameterField(parameter preset.ParameterInfo, value any, supplied bool) tview.FormItem {
	label := parameter.Name
	if parameter.Required {
		label += " *"
	}
	if parameter.Type == "boolean" && !parameter.Secret {
		checked, _ := parameter.Default.(bool)
		if supplied {
			checked = fmt.Sprint(value) == "true"
		}
		return tview.NewCheckbox().SetLabel(label).SetChecked(checked)
	}
	field := tview.NewInputField().SetLabel(label)
	if parameter.Secret {
		field.SetMaskCharacter('*')
		if parameter.HasDefault {
			field.SetPlaceholder("Preset default")
		}
	}
	if supplied {
		field.SetText(fmt.Sprint(value))
	} else if parameter.HasDefault && !parameter.Secret {
		field.SetText(fmt.Sprint(parameter.Default))
	}
	return field
}

func presetParameterAnswer(loaded *preset.Loaded, parameter preset.ParameterInfo, item tview.FormItem) (preset.TextValue, bool, string) {
	var answer preset.TextValue
	switch field := item.(type) {
	case *tview.Checkbox:
		answer = preset.TextValue(fmt.Sprint(field.IsChecked()))
	case *tview.InputField:
		answer = preset.TextValue(field.GetText())
	}
	if parameter.Required && answer == "" {
		return "", false, fmt.Sprintf("Parameter %q is required.", parameter.Name)
	}
	if answer == "" && (parameter.Type != "string" || parameter.Secret) {
		return "", false, ""
	}
	if err := loaded.ValidateAnswer(parameter.Name, answer); err != nil {
		return "", false, err.Error()
	}
	return answer, true, ""
}
