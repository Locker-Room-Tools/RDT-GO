package main

import (
	"fmt"
	"slices"

	"github.com/rivo/tview"

	"rdt/internal/add"
	"rdt/internal/preset"
)

func (s *tuiStack) suggest() {
	if s.dir != "" && !s.named {
		return
	}
	var catalog *preset.InstanceCatalog
	if s.named {
		var err error
		catalog, err = preset.Instances(s.dir)
		if err != nil {
			s.ui.status.SetText(err.Error())
			return
		}
	}
	list := tview.NewList().ShowSecondaryText(false)
	for _, provider := range s.requests {
		for _, candidate := range stackCompanions(provider, catalog) {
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
	}
	if list.GetItemCount() == 0 {
		s.ui.status.SetText("No additional companions for this stack.")
		return
	}
	s.ui.show("Stack · Suggested companions", "Enter Configure   Esc Stack", list, list, s.show)
}

func stackCompanions(source add.PresetRequest, catalog *preset.InstanceCatalog) []add.PresetRequest {
	if source.Name != "" {
		var candidates []add.PresetRequest
		for _, id := range catalog.Consumers(source.ID) {
			info := catalog.Lookup(id)
			candidates = append(candidates, add.PresetRequest{ID: id, References: map[string]string{info.Reference.Parameter: source.Name}})
		}
		return candidates
	}
	// Legacy stacks use standalone parameter overrides.
	id := add.DatabaseAdmin(source.ID)
	switch source.ID {
	case "prometheus":
		id = "grafana"
	case "elasticsearch":
		id = "kibana"
	case "kafka":
		id = "kafka-ui"
	}
	if id == "" {
		return nil
	}
	candidate := add.PresetRequest{ID: id}
	if id == "kafka-ui" {
		if port, ok := source.Overrides["internal_port"]; ok {
			candidate.Overrides = map[string]any{"bootstrap_servers": fmt.Sprintf("kafka:%v", port)}
		}
	} else if add.DatabaseAdmin(source.ID) != "" {
		candidate.Overrides = map[string]any{"db_host": source.ID}
	}
	return []add.PresetRequest{candidate}
}
