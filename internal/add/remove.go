package add

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"

	"go.yaml.in/yaml/v3"

	"rdt/internal/history"
)

type RemoveResult struct {
	ChangeResult
	Service        string   `json:"service"`
	Scope          string   `json:"scope"`
	ServicePresent bool     `json:"service_present"`
	Dependents     []string `json:"dependents"`
}

// Remove removes one explicit service entry from the selected Compose file.
func Remove(paths ComposeFiles, name string, dryRun bool) (RemoveResult, error) {
	return remove(paths, name, dryRun, nil)
}

// RemoveConfirmed applies the removal preview only if the caller approves it.
func RemoveConfirmed(paths ComposeFiles, name string, confirm func(RemoveResult) (bool, error)) (RemoveResult, error) {
	if confirm == nil {
		return RemoveResult{}, errors.New("approval is required for a confirmed removal")
	}
	return remove(paths, name, false, confirm)
}

func remove(paths ComposeFiles, name string, dryRun bool, confirm func(RemoveResult) (bool, error)) (RemoveResult, error) {
	if name == "" || paths.Output == "" {
		return RemoveResult{}, &Failure{Kind: InputFailure, Err: errors.New("remove requires a service name and a Compose file")}
	}
	project, err := paths.open()
	if err != nil {
		return RemoveResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	defer project.root.Close()

	if project.target.info == nil {
		return RemoveResult{}, &Failure{Kind: ProjectFailure, Err: errors.New("the selected Compose file does not exist")}
	}
	if err := checkArtifacts(project.root, project.target.name, nil); err != nil {
		return RemoveResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}

	result, merged, edit, err := planRemoval(project, name)
	if err != nil {
		return RemoveResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}

	var diff bytes.Buffer
	if dryRun || confirm != nil {
		writeRemovalDiff(&diff, project.target.name, project.target.data, edit)
	}
	var approve func(ChangeResult) (bool, error)
	if confirm != nil {
		approve = func(change ChangeResult) (bool, error) {
			preview := result
			preview.ChangeResult = change
			return confirm(preview)
		}
	}
	entry := historyEntry(history.Remove, project.target, 1, nil)
	result.ChangeResult, err = finishProjectChange(project, paths.Output, merged, nil, Options{}, dryRun, false, diff.String(), approve, entry)
	return result, err
}

// RemovableServices lists explicit service entries in the selected write target.
func RemovableServices(paths ComposeFiles) ([]string, error) {
	project, err := paths.open()
	if err != nil {
		return nil, err
	}
	defer project.root.Close()

	target, err := parseMapping(bytes.TrimPrefix(project.target.data, bom))
	if err != nil {
		return nil, errors.New("cannot read the selected Compose mapping")
	}
	if target == nil {
		return nil, nil
	}
	section, err := lookup(target, "services")
	if err != nil {
		return nil, errors.New("cannot read service definitions for removal")
	}
	if section == nil || section.Tag == "!reset" || !slices.Contains(target.Content, section) || section.Kind == yaml.AliasNode {
		return nil, nil
	}

	var names []string
	err = eachEntry(section, func(key, _ *yaml.Node) error {
		if key.Tag == "!!str" {
			names = append(names, key.Value)
		}
		return nil
	})
	if err != nil {
		return nil, errors.New("cannot read service definitions for removal")
	}
	slices.Sort(names)
	return names, nil
}

func planRemoval(project composeProject, name string) (RemoveResult, []byte, removalEdit, error) {
	original := project.target.data
	source := bytes.TrimPrefix(original, bom)
	target, err := parseMapping(source)
	if err != nil || target == nil {
		return RemoveResult{}, nil, removalEdit{}, errors.New("cannot read the selected Compose mapping")
	}

	result := RemoveResult{Service: name, Scope: "compose", Dependents: []string{}}
	var base *yaml.Node
	if project.base != nil {
		var err error
		base, err = parseOverrideBase(*project.base, target)
		if err != nil {
			return RemoveResult{}, nil, removalEdit{}, errors.New("cannot evaluate the base and override mappings for removal")
		}
		result.Scope = "override"
	} else if include, err := lookup(target, "include"); err != nil || include != nil {
		return RemoveResult{}, nil, removalEdit{}, errors.New("cannot determine service removal in a Compose file with a top-level include")
	}

	section, service, err := locateService(target, name)
	if err != nil || section == nil || section.Kind != yaml.MappingNode || !slices.Contains(target.Content, section) ||
		service == nil || !slices.Contains(section.Content, service) {
		return RemoveResult{}, nil, removalEdit{}, fmt.Errorf("service %q needs an explicit entry in the selected Compose file", name)
	}
	if section.Anchor != "" && referencesAnchor(target, section) {
		return RemoveResult{}, nil, removalEdit{}, errors.New("cannot edit a services mapping shared by a YAML alias")
	}

	edit, updated, err := removeServiceEntry(source, target, section, service, name)
	if err != nil {
		return RemoveResult{}, nil, removalEdit{}, err
	}
	baseServices, _, err := serviceDefinitions(base)
	if err != nil {
		return RemoveResult{}, nil, removalEdit{}, err
	}
	selected, replacesBase, err := serviceDefinitions(updated)
	if err != nil {
		return RemoveResult{}, nil, removalEdit{}, err
	}
	if replacesBase {
		baseServices = nil
	}

	result.ServicePresent = servicePresent(baseServices[name], selected[name])
	result.Dependents, err = removalDependents(baseServices, selected, name)
	if err != nil {
		return RemoveResult{}, nil, removalEdit{}, err
	}

	prefix := len(original) - len(source)
	edit.start += prefix
	edit.end += prefix
	merged := slices.Concat(original[:edit.start], edit.replacement, original[edit.end:])
	return result, merged, edit, nil
}

func serviceDefinitions(root *yaml.Node) (map[string]yaml.Node, bool, error) {
	if root == nil {
		return nil, false, nil
	}

	section, err := lookup(root, "services")
	if err != nil || section == nil {
		return nil, false, err
	}
	section = dereference(section)
	if section.Tag == "!reset" {
		return nil, true, nil
	}

	var services map[string]yaml.Node
	if section.Kind != yaml.MappingNode || section.Decode(&services) != nil {
		return nil, false, errors.New("cannot read service definitions for removal")
	}
	return services, section.Tag == "!override", nil
}

func removalDependents(base, selected map[string]yaml.Node, name string) ([]string, error) {
	names := make(map[string]bool)
	for _, services := range []map[string]yaml.Node{base, selected} {
		for service := range services {
			names[service] = true
		}
	}

	dependents := []string{}
	for _, service := range slices.Sorted(maps.Keys(names)) {
		baseNode, selectedNode := base[service], selected[service]
		if service == name || !servicePresent(baseNode, selectedNode) {
			continue
		}

		overlay := dereference(&selectedNode)
		edge, err := dependencyDeclaration(overlay)
		if err != nil {
			return nil, err
		}
		match, replacesDependency, err := dependsOn(edge, name)
		if err != nil {
			return nil, err
		}
		if !match && !replacesDependency && overlay.Tag != "!override" {
			baseEdge, err := dependencyDeclaration(dereference(&baseNode))
			if err != nil {
				return nil, err
			}
			match, _, err = dependsOn(baseEdge, name)
			if err != nil {
				return nil, err
			}
		}

		if match {
			dependents = append(dependents, service)
		}
	}
	return dependents, nil
}

func servicePresent(base, selected yaml.Node) bool {
	overlay := dereference(&selected)
	if overlay.Kind != 0 {
		return overlay.Tag != "!reset"
	}
	underlay := dereference(&base)
	return underlay.Kind != 0 && underlay.Tag != "!reset"
}

func dependencyDeclaration(service *yaml.Node) (*yaml.Node, error) {
	if service.Kind == 0 || service.Tag == "!reset" {
		return nil, nil
	}
	if service.Kind != yaml.MappingNode {
		return nil, errors.New("cannot check depends_on for a service that is not a mapping")
	}
	edge, err := lookup(service, "depends_on")
	if edge != nil {
		edge = dereference(edge)
	}
	return edge, err
}

func dependsOn(node *yaml.Node, name string) (match, replacesDependency bool, err error) {
	if node == nil {
		return false, false, nil
	}
	if node.Tag == "!reset" {
		return false, true, nil
	}

	switch node.Kind {
	case yaml.MappingNode:
		match, err := lookup(node, name)
		if match != nil {
			return dereference(match).Tag != "!reset", true, err
		}
		return false, node.Tag == "!override", err
	case yaml.SequenceNode:
		return slices.ContainsFunc(node.Content, func(child *yaml.Node) bool {
			child = dereference(child)
			return child.Kind == yaml.ScalarNode && child.Value == name
		}), node.Tag == "!override", nil
	default:
		return false, false, errors.New("cannot check an unsupported depends_on declaration")
	}
}

func dereference(node *yaml.Node) *yaml.Node {
	if node.Kind == yaml.AliasNode {
		return node.Alias
	}
	return node
}
