package add

import (
	"errors"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

var (
	containerNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]+$`)
	cpuLimitPattern      = regexp.MustCompile(`^(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)$`)
	memoryLimitPattern   = regexp.MustCompile(`(?i)^([0-9]+)(b|kb?|mb?|gb?)?$`)
)

type serviceField struct {
	key   string
	value *yaml.Node
}

func (options Options) serviceFields() ([]serviceField, error) {
	var fields []serviceField
	if name := options.ContainerName; name != nil {
		if !containerNamePattern.MatchString(*name) {
			return nil, errors.New("container name must start with an ASCII letter or digit and contain at least two characters using only ASCII letters, digits, periods, underscores, or hyphens")
		}
		fields = append(fields, serviceField{"container_name", yamlString(*name)})
	}
	if cpus := options.CPUs; cpus != nil {
		count, err := strconv.ParseFloat(*cpus, 64)
		// Docker Engine represents the limit as a signed count of nanocpus.
		if err != nil || !cpuLimitPattern.MatchString(*cpus) || count < 1e-9 || count*1e9 >= float64(math.MaxInt64) {
			return nil, errors.New("CPU limit must be a positive decimal core count representable in nanocpus")
		}
		value := &yaml.Node{Kind: yaml.ScalarNode, Value: strconv.FormatFloat(count, 'f', -1, 64)}
		fields = append(fields, serviceField{"cpus", value})
	}
	if memory := options.Memory; memory != nil {
		if !validMemoryLimit(*memory) {
			return nil, errors.New("memory limit must be a positive whole number of bytes or use a unit such as k, m, or g, and fit in a signed 64-bit byte count")
		}
		fields = append(fields, serviceField{"mem_limit", yamlString(*memory)})
	}
	return fields, nil
}

func validMemoryLimit(value string) bool {
	parts := memoryLimitPattern.FindStringSubmatch(value)
	if parts == nil {
		return false
	}
	amount, err := strconv.ParseUint(parts[1], 10, 63)
	if err != nil || amount == 0 {
		return false
	}
	var shift uint
	switch strings.TrimSuffix(strings.ToLower(parts[2]), "b") {
	case "k":
		shift = 10
	case "m":
		shift = 20
	case "g":
		shift = 30
	}
	return amount <= math.MaxInt64>>shift
}

func setPresetServiceFields(fragment []byte, fields, healthcheckFields []serviceField, dependencies ...StartupDependency) ([]byte, error) {
	root, err := validateFragment(fragment)
	if err != nil {
		return nil, err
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
	for _, field := range fields {
		setMappingField(service, field)
	}
	if len(healthcheckFields) != 0 {
		if err := setHealthcheckFields(root, service, healthcheckFields); err != nil {
			return nil, err
		}
	}
	if len(dependencies) != 0 {
		if err := setStartupDependencies(service, dependencies); err != nil {
			return nil, err
		}
	}
	return yaml.Marshal(root)
}

func setMappingField(mapping *yaml.Node, field serviceField) {
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == field.key {
			mapping.Content[i+1] = field.value
			return
		}
	}
	mapping.Content = append(mapping.Content, yamlString(field.key), field.value)
}
