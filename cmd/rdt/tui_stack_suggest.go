package main

import (
	"fmt"
	"slices"

	"github.com/rivo/tview"

	"rdt/internal/add"
	"rdt/internal/preset"
)

func (s *tuiStack) suggest() {
	if s.dir != "" {
		return
	}
	list := tview.NewList().ShowSecondaryText(false)
	for _, provider := range s.requests {
		candidate := stackCompanion(provider)
		if candidate.ID == "" || s.named && !preset.SupportsInstances(candidate.ID) {
			continue
		}
		source := provider.ID
		if s.named {
			source = provider.Name
			candidate.Name = s.availableName(candidate.ID)
		}
		if slices.ContainsFunc(s.requests, func(existing add.PresetRequest) bool {
			return existing.ID == candidate.ID
		}) {
			continue
		}
		list.AddItem(candidate.ID+" for "+source, "", 0, func() {
			s.edit(len(s.requests), candidate)
		})
	}
	if list.GetItemCount() == 0 {
		s.ui.status.SetText("No additional companions for this stack.")
		return
	}
	s.ui.show("Stack · Suggested companions", "Enter Configure   Esc Stack", list, list, s.show)
}

func stackCompanion(source add.PresetRequest) add.PresetRequest {
	id := add.DatabaseAdmin(source.ID)
	switch source.ID {
	case "prometheus":
		id = "grafana"
	case "elasticsearch":
		id = "kibana"
	case "kafka":
		id = "kafka-ui"
	}
	candidate := add.PresetRequest{ID: id}
	if source.Name != "" {
		if key, _, _ := add.BundleInstanceReference(id); key != "" {
			candidate.References = map[string]string{key: source.Name}
		}
	} else if id == "kafka-ui" {
		if port, ok := source.Overrides["internal_port"]; ok {
			candidate.Overrides = map[string]any{"bootstrap_servers": fmt.Sprintf("kafka:%v", port)}
		}
	} else if add.DatabaseAdmin(source.ID) != "" {
		candidate.Overrides = map[string]any{"db_host": source.ID}
	}
	return candidate
}
