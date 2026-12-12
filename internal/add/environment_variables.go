package add

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/compose-spec/compose-go/v2/template"
	"go.yaml.in/yaml/v3"
)

var environmentName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*`)

func requiredEnvironment(files []string) (map[string]bool, []os.FileInfo, error) {
	required := make(map[string]bool)
	var sources []os.FileInfo
	for index, path := range files {
		snapshot, err := readEnvironmentSource(path)
		if err != nil || snapshot.info == nil {
			return nil, nil, fmt.Errorf("input Compose file %d must be a readable regular file", index+1)
		}
		root, err := parseMapping(snapshot.data)
		if err != nil || root == nil {
			return nil, nil, fmt.Errorf("input Compose file %d must contain one YAML mapping", index+1)
		}
		if err := collectEnvironment(root, required, make(map[*yaml.Node]bool)); err != nil {
			return nil, nil, fmt.Errorf("invalid variable interpolation in Compose file %d", index+1)
		}
		sources = append(sources, snapshot.info)
	}
	return required, sources, nil
}

func readEnvironmentSource(path string) (composeSnapshot, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return composeSnapshot{}, err
	}
	defer root.Close()
	return readCompose(root, filepath.Base(path))
}

func collectEnvironment(node *yaml.Node, required map[string]bool, visited map[*yaml.Node]bool) error {
	if visited[node] {
		return nil
	}
	visited[node] = true
	switch node.Kind {
	case yaml.MappingNode:
		for i := 1; i < len(node.Content); i += 2 {
			if err := collectEnvironment(node.Content[i], required, visited); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		for _, child := range node.Content {
			if err := collectEnvironment(child, required, visited); err != nil {
				return err
			}
		}
	case yaml.AliasNode:
		return collectEnvironment(node.Alias, required, visited)
	case yaml.ScalarNode:
		if strings.Contains(node.Value, "$") {
			return collectInterpolation(node.Value, required)
		}
	}
	return nil
}

func collectInterpolation(value string, required map[string]bool) error {
	record := func(name string) (string, bool) {
		if prefix := environmentName.FindString(name); prefix != "" && prefix == name {
			required[name] = true
		}
		return "", false
	}
	braced := func(expression string, _ template.Mapping) (string, bool, error) {
		name := environmentName.FindString(expression)
		if name == "" {
			return "", false, errors.New("invalid environment variable name")
		}
		operator := strings.TrimPrefix(expression[len(name):], ":")
		switch {
		case expression == name || strings.HasPrefix(operator, "?"):
			record(name)
		case strings.HasPrefix(operator, "-"):
			return "", true, collectInterpolation(operator[1:], required)
		case strings.HasPrefix(operator, "+"):
			// A replacement is inactive when starting with an unset environment.
		default:
			return "", false, errors.New("invalid environment variable operator")
		}
		return "", true, nil
	}
	collect := func(part string) error {
		_, err := template.SubstituteWithOptions(part, record, template.WithoutLogging, template.WithSubstitutionFunction(braced))
		return err
	}
	// Compose may consume adjacent expressions in one match, evaluating the
	// suffix without our callback. Keep each outer expression independent.
	start, depth := 0, 0
	for i := 0; i < len(value); i++ {
		switch {
		case value[i] == '$' && i+1 < len(value) && value[i+1] == '$':
			i++
		case value[i] == '$' && i+1 < len(value) && value[i+1] == '{':
			depth++
			i++
		case value[i] == '{' && depth > 0:
			depth++
		case value[i] == '}' && depth > 0:
			depth--
			if depth == 0 {
				if err := collect(value[start : i+1]); err != nil {
					return err
				}
				start = i + 1
			}
		}
	}
	return collect(value[start:])
}
