package add

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

var errUnsafeComposeReference = errors.New("cannot verify a Compose reference within the configured project directory")

type ComposeService struct {
	Name      string   `json:"name"`
	DependsOn []string `json:"depends_on"`
}

// InspectCompose projects service names and direct dependencies without loading referenced files.
func InspectCompose(paths ComposeFiles) ([]ComposeService, error) {
	project, err := paths.open()
	if err != nil {
		return nil, errors.New("expected readable regular Compose files in the configured project directory")
	}
	defer project.root.Close()
	if project.target.info == nil {
		return nil, errors.New("expected readable regular Compose files in the configured project directory")
	}

	services := make(map[string]map[string]bool)
	files := []*composeSnapshot{&project.target}
	if project.base != nil {
		files = []*composeSnapshot{project.base, &project.target}
	}
	for _, file := range files {
		mapping, err := parseMapping(bytes.TrimPrefix(file.data, bom))
		if err != nil {
			return nil, errors.New("cannot parse the supplied Compose mappings")
		}
		if mapping != nil {
			refs := cleanupReferences{scope: project.root}
			if err := refs.walk(mapping, "", make(map[cleanupVisit]bool)); err != nil {
				return nil, errUnsafeComposeReference
			}
		}
		if err := inspectServices(mapping, services); err != nil {
			return nil, errors.New("cannot read the supplied Compose service names and depends_on declarations")
		}
	}

	result := make([]ComposeService, 0, len(services))
	for _, name := range slices.Sorted(maps.Keys(services)) {
		dependencies := slices.Sorted(maps.Keys(services[name]))
		if dependencies == nil {
			dependencies = []string{}
		}
		result = append(result, ComposeService{Name: name, DependsOn: dependencies})
	}
	return result, nil
}

func inspectServices(mapping *yaml.Node, services map[string]map[string]bool) error {
	definitions, replacesServices, err := serviceDefinitions(mapping)
	if err != nil {
		return err
	}
	if replacesServices {
		clear(services)
	}
	for name, definition := range definitions {
		if !composeServiceName.MatchString(name) {
			return errors.New("invalid Compose service name")
		}
		service := dereference(&definition)
		if service.Tag == "!reset" {
			delete(services, name)
			continue
		}
		edges, err := dependencyDeclaration(service)
		if err != nil {
			return err
		}
		if services[name] == nil || service.Tag == "!override" {
			services[name] = make(map[string]bool)
		}
		if err := inspectDependencies(edges, services[name]); err != nil {
			return err
		}
	}
	return nil
}

func inspectDependencies(node *yaml.Node, edges map[string]bool) error {
	if node == nil {
		return nil
	}
	if node.Tag == "!reset" || node.Tag == "!override" {
		clear(edges)
	}
	if node.Tag == "!reset" {
		return nil
	}
	switch node.Kind {
	case yaml.SequenceNode:
		for _, child := range node.Content {
			child = dereference(child)
			if child.Kind != yaml.ScalarNode || child.Tag != "!!str" || !composeServiceName.MatchString(child.Value) {
				return errors.New("invalid Compose dependency name")
			}
			edges[child.Value] = true
		}
	case yaml.MappingNode:
		var declarations map[string]yaml.Node
		if err := node.Decode(&declarations); err != nil {
			return err
		}
		for name, value := range declarations {
			if !composeServiceName.MatchString(name) {
				return errors.New("invalid Compose dependency name")
			}
			if dereference(&value).Tag == "!reset" {
				delete(edges, name)
			} else {
				edges[name] = true
			}
		}
	default:
		return errors.New("cannot check an unsupported depends_on declaration")
	}
	return nil
}

// projectReference checks project-local metadata without following symlinks.
func projectReference(root *os.Root, path string) bool {
	if path == "" {
		return true
	}
	if !filepath.IsLocal(path) || strings.ContainsAny(path, `:\`) {
		return false
	}
	parts := strings.Split(filepath.ToSlash(path), "/")
	if slices.Contains(parts, "..") {
		return false
	}
	var prefix string
	for _, part := range parts {
		prefix = filepath.Join(prefix, part)
		if prefix == "" {
			continue
		}
		info, err := root.Lstat(prefix)
		if errors.Is(err, os.ErrNotExist) {
			return true
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}
