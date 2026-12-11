package add

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"rdt/internal/history"
)

type ServiceOverride struct {
	Image      string
	ClearPorts bool
	Replace    bool
}

func OverrideService(paths ComposeFiles, service string, changes ServiceOverride, dryRun bool) (ChangeResult, error) {
	if paths.Base == "" || paths.Output == "" {
		return ChangeResult{}, &Failure{Kind: InputFailure, Err: errors.New("an explicit base and override path are required")}
	}
	if changes.Image == "" && !changes.ClearPorts {
		return ChangeResult{}, &Failure{Kind: InputFailure, Err: errors.New("specify --image or --clear-ports")}
	}
	if strings.Contains(changes.Image, "$") || strings.ContainsFunc(changes.Image, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return ChangeResult{}, &Failure{Kind: InputFailure, Err: errors.New("--image requires a literal image reference without whitespace")}
	}

	project, err := paths.open()
	if err != nil {
		return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}
	defer project.root.Close()
	target := project.target
	if err := checkArtifacts(project.root, target.name, nil); err != nil {
		return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}

	fields := &yaml.Node{Kind: yaml.MappingNode}
	if changes.Image != "" {
		fields.Content = append(fields.Content, yamlString("image"), yamlString(changes.Image))
	}
	if changes.ClearPorts {
		reset := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!reset", Style: yaml.FlowStyle}
		fields.Content = append(fields.Content, yamlString("ports"), reset)
	}

	merged, edits, err := planServiceOverride(target.data, *project.base, service, fields, changes.Replace)
	if err != nil {
		return ChangeResult{}, &Failure{Kind: ProjectFailure, Err: err}
	}

	return finishChange(project, paths.Output, merged, edits, nil, Options{}, dryRun, false, nil, history.Override)
}

func planServiceOverride(original []byte, base composeSnapshot, name string, fields *yaml.Node, replace bool) ([]byte, []composeEdit, error) {
	source := bytes.TrimPrefix(original, bom)
	override, err := parseMapping(source)
	if err != nil {
		return nil, nil, fmt.Errorf("existing Compose override: %w", err)
	}

	baseRoot, err := parseOverrideBase(base, override)
	if err != nil {
		return nil, nil, err
	}

	_, baseService, err := locateService(baseRoot, name)
	if err != nil {
		return nil, nil, fmt.Errorf("base Compose %q: %w", base.name, err)
	}
	if baseService == nil {
		return nil, nil, fmt.Errorf("service %q does not exist in base Compose %q", name, base.name)
	}
	if baseService.Kind == yaml.AliasNode {
		baseService = baseService.Alias
	}
	if baseService.Kind != yaml.MappingNode || baseService.Tag == "!reset" {
		return nil, nil, fmt.Errorf("base service %q must be defined as a mapping", name)
	}

	services, service, err := locateService(override, name)
	if err != nil {
		return nil, nil, err
	}

	for _, entry := range []struct {
		parent, node *yaml.Node
		label        string
	}{{nil, override, "override document"}, {override, services, "services section"}, {services, service, "service " + name}} {
		if entry.node == nil {
			continue
		}
		node := entry.node
		if node.Kind != yaml.MappingNode || node.Tag == "!reset" ||
			(node.Anchor != "" && referencesAnchor(override, node)) ||
			(entry.parent != nil && !slices.Contains(entry.parent.Content, node)) {
			return nil, nil, fmt.Errorf("cannot safely extend the %s in the override", entry.label)
		}
	}

	if service == nil {
		fragment, err := yaml.Marshal(yamlMapping("services", yamlMapping(name, fields)))
		if err != nil {
			return nil, nil, err
		}
		return mergeCompose(original, fragment, nil, "")
	}

	if replace {
		return replaceServiceFields(original, override, services, service, fields)
	}
	if err := checkEntryConflicts("override", service, fields); err != nil {
		return nil, nil, fmt.Errorf("service %q: %w", name, err)
	}
	edit, err := insertEntries(source, service, fields)
	if err != nil {
		return nil, nil, err
	}
	edit.offset += len(original) - len(source)
	return renderComposeEdits(original, []composeEdit{edit})
}

func referencesAnchor(root, anchor *yaml.Node) bool {
	if root.Alias == anchor {
		return true
	}
	return slices.ContainsFunc(root.Content, func(child *yaml.Node) bool {
		return referencesAnchor(child, anchor)
	})
}

func locateService(root *yaml.Node, name string) (services, service *yaml.Node, err error) {
	if root == nil {
		return nil, nil, nil
	}
	services, err = lookup(root, "services")
	if err != nil || services == nil {
		return services, nil, err
	}

	mapping := services
	if mapping.Kind == yaml.AliasNode {
		mapping = mapping.Alias
	}
	if mapping.Kind != yaml.MappingNode {
		return services, nil, errors.New("expected a mapping in the services section")
	}

	service, err = lookup(services, name)
	return services, service, err
}

func yamlMapping(key string, value *yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{yamlString(key), value}}
}

func yamlString(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}
