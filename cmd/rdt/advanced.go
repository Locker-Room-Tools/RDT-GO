package main

import (
	"fmt"
	"strings"

	"github.com/rivo/tview"

	"rdt/internal/add"
	"rdt/internal/preset"
)

type setting struct {
	name  string
	value **string
}

func advancedFields(loaded *preset.Loaded, answers map[string]any, options *add.Options) ([]setting, error) {
	result, err := loaded.Render(answers)
	if err != nil {
		return nil, err
	}
	fields := []setting{{"cpus", &options.CPUs}, {"memory", &options.Memory}, {"container-name", &options.ContainerName}}
	if add.HasProbe(result.Compose) {
		h := &options.Healthcheck
		fields = append(fields,
			setting{"healthcheck-interval", &h.Interval},
			setting{"healthcheck-timeout", &h.Timeout},
			setting{"healthcheck-start-period", &h.StartPeriod},
			setting{"healthcheck-start-interval", &h.StartInterval},
			setting{"healthcheck-retries", &h.Retries},
		)
	} else {
		options.Healthcheck = add.HealthcheckTimings{}
	}
	return fields, nil
}

func (s setting) text() string {
	if *s.value == nil {
		return ""
	}
	return **s.value
}

func (s setting) set(text string) {
	*s.value = nil
	if text != "" {
		*s.value = &text
	}
}

func wizardAdvanced(paths add.ComposeFiles, loaded *preset.Loaded, answers map[string]any, options *add.Options, read func(string, bool) (string, error)) error {
	fields, err := advancedFields(loaded, answers, options)
	if err != nil {
		return err
	}
	for _, f := range fields {
		line, err := read(fmt.Sprintf("%s [%s] (blank to reset) ", f.name, f.text()), false)
		if err != nil {
			return err
		}
		f.set(line)
	}
	choices, err := add.StartupChoices(paths)
	if err != nil {
		return err
	}
	options.Dependencies = nil
	for _, choice := range choices {
		values := "service_started"
		if choice.Condition == "service_healthy" {
			values += " or service_healthy"
		}
		line, err := read("Wait for "+choice.Service+" ("+values+", blank to skip) ", false)
		if err != nil {
			return err
		}
		if condition := strings.TrimSpace(line); condition != "" {
			options.Dependencies = append(options.Dependencies, add.StartupDependency{Service: choice.Service, Condition: condition})
		}
	}
	return nil
}

func (ui *serviceTUI) advanced(answers map[string]any, options *add.Options, back func()) {
	draft := *options
	fields, err := advancedFields(ui.loaded, answers, &draft)
	if err != nil {
		ui.status.SetText(err.Error())
		return
	}
	choices, err := add.StartupChoices(ui.paths)
	if err != nil {
		ui.status.SetText(err.Error())
		return
	}
	form := tview.NewForm().SetItemPadding(0)
	for _, f := range fields {
		form.AddInputField(f.name, f.text(), 24, nil, f.set)
	}
	for _, choice := range choices {
		values := []string{"Skip", "service_started"}
		if choice.Condition == "service_healthy" {
			values = append(values, "service_healthy")
		}
		index := 0
		for _, dep := range options.Dependencies {
			if dep.Service == choice.Service {
				index = 1
				if dep.Condition == "service_healthy" && len(values) == 3 {
					index = 2
				}
			}
		}
		form.AddDropDown("Wait for "+choice.Service, values, index, nil)
	}
	form.AddButton("Save", func() {
		draft.Dependencies = nil
		for i, choice := range choices {
			index, value := form.GetFormItem(len(fields) + i).(*tview.DropDown).GetCurrentOption()
			if index > 0 {
				draft.Dependencies = append(draft.Dependencies, add.StartupDependency{Service: choice.Service, Condition: value})
			}
		}
		*options = draft
		back()
	})
	ui.showWithTarget("Advanced settings", "Tab Move   Blank resets   Esc Cancel", form, form, back)
}
