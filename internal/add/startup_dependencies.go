package add

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/graph"
	"github.com/compose-spec/compose-go/v2/loader"
	"github.com/compose-spec/compose-go/v2/types"
	"go.yaml.in/yaml/v3"
)

// StartupDependency makes the added service wait for an existing service.
type StartupDependency struct {
	Service   string
	Condition string
}

func validateStartupDependencies(dependencies []StartupDependency) error {
	seen := make(map[string]bool)
	for _, dependency := range dependencies {
		if !composeServiceName.MatchString(dependency.Service) {
			return errors.New("--depends-on expects a Compose service name")
		}
		if dependency.Condition != types.ServiceConditionStarted && dependency.Condition != types.ServiceConditionHealthy {
			return errors.New("--depends-on condition must be service_started or service_healthy")
		}
		if seen[dependency.Service] {
			return fmt.Errorf("--depends-on repeats service %q", dependency.Service)
		}
		seen[dependency.Service] = true
	}
	return nil
}

func setStartupDependencies(service *yaml.Node, dependencies []StartupDependency) error {
	existing, err := lookup(service, "depends_on")
	if err != nil {
		return err
	}
	mapping := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if existing != nil {
		node := dereference(existing)
		if hasMergeDirective(node) {
			return errors.New("cannot add startup dependencies to a preset depends_on with a Compose merge directive")
		}
		switch node.Kind {
		case yaml.MappingNode:
			mapping.Content = slices.Clone(node.Content)
		case yaml.SequenceNode:
			for _, entry := range node.Content {
				entry = dereference(entry)
				if entry.Kind != yaml.ScalarNode || entry.Tag != "!!str" {
					return errors.New("expected a service name in preset depends_on")
				}
				mapping.Content = append(mapping.Content, entry, dependencyCondition(types.ServiceConditionStarted))
			}
		default:
			return errors.New("expected a list or mapping in preset depends_on")
		}
		if slices.Contains(service.Content, existing) {
			mapping.Anchor = existing.Anchor
		}
	}
	for _, dependency := range dependencies {
		match, err := lookup(mapping, dependency.Service)
		if err != nil {
			return err
		}
		if match != nil {
			return fmt.Errorf("preset already depends on service %q", dependency.Service)
		}
		mapping.Content = append(mapping.Content, yamlString(dependency.Service), dependencyCondition(dependency.Condition))
	}
	setMappingField(service, serviceField{"depends_on", mapping})
	return nil
}

func dependencyCondition(condition string) *yaml.Node {
	return &yaml.Node{
		Kind:    yaml.MappingNode,
		Tag:     "!!map",
		Content: []*yaml.Node{yamlString("condition"), yamlString(condition)},
	}
}

func (project composeProject) checkStartupDependencies(merged []byte, dependencies []StartupDependency) error {
	model, err := project.model(merged)
	if err != nil {
		return fmt.Errorf("read Compose startup dependencies: %w", err)
	}
	if model["include"] != nil {
		return errors.New("--depends-on requires Compose files without include")
	}

	services, _ := model["services"].(map[string]any)
	for _, dependency := range dependencies {
		service, ok := services[dependency.Service].(map[string]any)
		if !ok {
			return fmt.Errorf("unknown Compose service %q in the selected Compose files", dependency.Service)
		}
		if dependency.Condition == types.ServiceConditionHealthy && !hasStartupHealthcheck(service) {
			return fmt.Errorf("service %q needs an enabled Compose healthcheck for service_healthy", dependency.Service)
		}
	}

	graphProject := &types.Project{Services: make(types.Services, len(services))}
	for name, definition := range services {
		service, _ := definition.(map[string]any)
		if service["extends"] != nil {
			return errors.New("--depends-on requires Compose services without extends")
		}
		edges, _ := service["depends_on"].(map[string]any)
		config := types.ServiceConfig{}
		config.DependsOn = make(types.DependsOnConfig, len(edges))
		for target, definition := range edges {
			if strings.Contains(target, "$") {
				return errors.New("--depends-on requires literal service references in Compose dependencies")
			}
			edge, _ := definition.(map[string]any)
			required := edge["required"] != false
			config.DependsOn[target] = types.ServiceDependency{Required: required}
		}
		graphProject.Services[name] = config
	}
	return graph.CheckCycle(graphProject)
}

func hasStartupHealthcheck(service map[string]any) bool {
	healthcheck, _ := service["healthcheck"].(map[string]any)
	if disabled, exists := healthcheck["disable"]; exists && disabled != false {
		return false
	}
	switch test := healthcheck["test"].(type) {
	case string:
		return strings.TrimSpace(test) != ""
	case []any:
		if len(test) < 2 || (test[0] != "CMD" && test[0] != "CMD-SHELL") {
			return false
		}
		command, _ := test[1].(string)
		return strings.TrimSpace(command) != ""
	default:
		return false
	}
}

func (project composeProject) model(merged []byte) (map[string]any, error) {
	files := make([]types.ConfigFile, 0, 2)
	if project.base != nil && len(project.base.data) != 0 {
		files = append(files, types.ConfigFile{Filename: project.base.name, Content: project.base.data})
	}
	files = append(files, types.ConfigFile{Filename: project.target.name, Content: merged})
	config := types.ConfigDetails{ConfigFiles: files}
	if project.root != nil {
		config.WorkingDir = project.root.Name()
	}
	return loader.LoadModelWithContext(context.Background(), config, func(options *loader.Options) {
		options.SetProjectName("rdt", true)
		// Check the selected file snapshots without loading environment or referenced files.
		options.SkipInterpolation = true
		options.SkipValidation = true
		options.SkipInclude = true
		options.SkipExtends = true
		options.ResolvePaths = false
	})
}
