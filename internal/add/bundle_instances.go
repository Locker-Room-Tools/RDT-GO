package add

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"rdt/internal/preset"
)

type instanceBinding struct {
	overrides  map[string]any
	dependency string
}

func resolveInstanceBindings(requests []PresetRequest) (map[string]instanceBinding, error) {
	if !slices.ContainsFunc(requests, func(request PresetRequest) bool {
		return request.Name != "" || len(request.References) != 0
	}) {
		return nil, nil
	}
	idsByName := make(map[string]string, len(requests))
	for i, request := range requests {
		if !preset.ValidInstanceName(request.Name) {
			return nil, fmt.Errorf("bundle preset %d needs a valid instance name", i+1)
		}
		if _, duplicate := idsByName[request.Name]; duplicate {
			return nil, fmt.Errorf("bundle repeats instance name %q", request.Name)
		}
		idsByName[request.Name] = request.ID
	}
	bindings := make(map[string]instanceBinding, len(requests))
	for _, request := range requests {
		binding, err := bindInstance(request, idsByName)
		if err != nil {
			return nil, fmt.Errorf("bundle instance %q: %w", request.Name, err)
		}
		bindings[request.Name] = binding
	}
	return bindings, nil
}

func bindInstance(request PresetRequest, idsByName map[string]string) (instanceBinding, error) {
	binding := instanceBinding{overrides: request.Overrides}
	parameter, providers, required := BundleInstanceReference(request.ID)
	provider := strings.Join(providers, " or ")
	if parameter == "db_host" {
		if _, supplied := request.Overrides["db_port"]; supplied {
			return binding, fmt.Errorf("named %s uses the internal port of its database instead of params.db_port", request.ID)
		}
	}
	if _, supplied := request.Overrides[parameter]; parameter != "" && supplied {
		return binding, fmt.Errorf("use references.%s to select a named %s instance", parameter, provider)
	}
	target, linked := request.References[parameter]
	if len(request.References) != 0 && (parameter == "" || !linked || len(request.References) != 1) {
		return binding, errors.New("unsupported instance reference parameter")
	}
	if !linked {
		if required {
			return binding, fmt.Errorf("references.%s must select a named %s instance", parameter, provider)
		}
		return binding, nil
	}
	if !slices.Contains(providers, idsByName[target]) {
		return binding, fmt.Errorf("references.%s must name a %s instance in the bundle", parameter, provider)
	}
	value := target
	if idsByName[target] == "prometheus" {
		value = "http://" + target + ":9090"
	}
	binding.overrides = make(map[string]any, len(request.Overrides)+1)
	maps.Copy(binding.overrides, request.Overrides)
	binding.overrides[parameter] = value
	binding.dependency = target
	return binding, nil
}

// BundleInstanceReference describes the optional or required reference for a v2 preset.
func BundleInstanceReference(id string) (parameter string, providers []string, required bool) {
	switch id {
	case "pgadmin":
		return "db_host", []string{"postgres"}, false
	case "phpmyadmin":
		return "db_host", []string{"mysql", "mariadb"}, true
	case "grafana":
		return "prometheus_url", []string{"prometheus"}, true
	default:
		return "", nil, false
	}
}
