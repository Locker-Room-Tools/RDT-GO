package add

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// DeclaredNetworks lists selectable Compose keys in the selected project files.
func DeclaredNetworks(paths ComposeFiles) ([]string, error) {
	project, err := paths.open()
	if err != nil {
		return nil, &Failure{Kind: ProjectFailure, Err: err}
	}
	defer project.root.Close()

	names, err := project.declaredResources("networks")
	if err != nil {
		return nil, &Failure{Kind: ProjectFailure, Err: err}
	}
	return names, nil
}

func (project composeProject) declaredResources(sectionKey string) ([]string, error) {
	target, err := parseMapping(project.target.data)
	if err != nil {
		return nil, fmt.Errorf("existing Compose: %w", err)
	}
	var base *yaml.Node
	if project.base != nil {
		base, err = parseOverrideBase(*project.base, target)
		if err != nil {
			return nil, err
		}
	}

	names := make(map[string]struct{})
	for _, root := range []*yaml.Node{base, target} {
		if root == nil {
			continue
		}
		section, err := lookup(root, sectionKey)
		if err != nil {
			return nil, err
		}
		if section == nil {
			continue
		}
		if section.Kind == yaml.AliasNode {
			section = section.Alias
		}
		switch section.Tag {
		case "!reset":
			clear(names)
			continue
		case "!override":
			clear(names)
		}
		var definitions map[string]yaml.Node
		if err := section.Decode(&definitions); err != nil {
			return nil, fmt.Errorf("read Compose %s: %w", sectionKey, err)
		}
		for name, definition := range definitions {
			if definition.Kind == yaml.AliasNode {
				definition = *definition.Alias
			}
			if definition.Tag == "!reset" {
				delete(names, name)
			} else if name != "" {
				names[name] = struct{}{}
			}
		}
	}
	result := make([]string, 0, len(names))
	for name := range names {
		result = append(result, name)
	}
	slices.Sort(result)
	return result, nil
}

func selectNetwork(fragment []byte, name string, override bool) ([]byte, error) {
	root, err := validateFragment(fragment)
	if err != nil {
		return nil, err
	}
	if override && hasMergeDirective(root) {
		return nil, errors.New("override additions cannot use !reset or !override in preset templates")
	}

	// The selected project owns the network definitions for this attachment.
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == "networks" {
			root.Content = slices.Delete(root.Content, i, i+2)
			break
		}
	}
	services, err := lookup(root, "services")
	if err != nil {
		return nil, err
	}
	service := services.Content[1]
	if service.Kind == yaml.AliasNode {
		copy := *service.Alias
		copy.Anchor = ""
		copy.Content = slices.Clone(copy.Content)
		service = &copy
		services.Content[1] = service
	}
	mode, err := lookup(service, "network_mode")
	if err != nil {
		return nil, err
	}
	if mode != nil {
		return nil, errors.New("cannot choose a Compose network for a preset with network_mode")
	}

	// Compose interpolates the short-form list values, so escape literal dollars in the key.
	attachment := &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{yamlString(strings.ReplaceAll(name, "$", "$$"))}}
	for i := 0; i < len(service.Content); i += 2 {
		if service.Content[i].Value == "networks" {
			service.Content[i+1] = attachment
			return yaml.Marshal(root)
		}
	}
	service.Content = append(service.Content, yamlString("networks"), attachment)
	return yaml.Marshal(root)
}
