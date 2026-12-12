package add

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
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
	byName := make(map[string]PresetRequest, len(requests))
	for i, request := range requests {
		if !preset.ValidInstanceName(request.Name) {
			return nil, fmt.Errorf("bundle preset %d needs a valid instance name", i+1)
		}
		if _, duplicate := byName[request.Name]; duplicate {
			return nil, fmt.Errorf("bundle repeats instance name %q", request.Name)
		}
		byName[request.Name] = request
	}
	bindings := make(map[string]instanceBinding, len(requests))
	for _, request := range requests {
		binding, err := bindInstance(request, byName)
		if err != nil {
			return nil, fmt.Errorf("bundle instance %q: %w", request.Name, err)
		}
		bindings[request.Name] = binding
	}
	return bindings, nil
}

func bindInstance(request PresetRequest, byName map[string]PresetRequest) (instanceBinding, error) {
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
	if !slices.Contains(providers, byName[target].ID) {
		return binding, fmt.Errorf("references.%s must name a %s instance in the bundle", parameter, provider)
	}
	value := target
	switch source := byName[target]; source.ID {
	case "prometheus":
		value = "http://" + target + ":9090"
	case "kafka":
		port := 9092
		if supplied, ok := source.Overrides["internal_port"]; ok {
			number, err := strconv.ParseUint(fmt.Sprint(supplied), 10, 16)
			if err != nil || number == 0 {
				return binding, errors.New("invalid Kafka internal port")
			}
			port = int(number)
		}
		value = fmt.Sprintf("%s:%d", target, port)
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
	case "mongo-express":
		return "db_host", []string{"mongodb"}, true
	case "kafka-ui":
		return "bootstrap_servers", []string{"kafka"}, true
	case "grafana":
		return "prometheus_url", []string{"prometheus"}, true
	default:
		return "", nil, false
	}
}
