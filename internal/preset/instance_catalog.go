package preset

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"go.yaml.in/yaml/v3"
)

type instanceDeclaration struct {
	Storage              string    `yaml:"storage"`
	ServicePort          yaml.Node `yaml:"service_port"`
	ServicePortParameter string    `yaml:"service_port_parameter"`
	Reference            *struct {
		Parameter     string    `yaml:"parameter"`
		Providers     []string  `yaml:"providers"`
		Required      yaml.Node `yaml:"required"`
		Value         string    `yaml:"value"`
		PortParameter string    `yaml:"port_parameter"`
	} `yaml:"reference"`
}

// InstanceInfo describes a built-in preset's named mode. Empty storage means
// the preset is available only in standalone and legacy modes.
type InstanceInfo struct {
	Storage              string
	ServicePortParameter string
	Reference            InstanceReference
	port                 int64
	portField            *parameter
}

// InstanceReference describes the single outgoing link of a named consumer.
type InstanceReference struct {
	Parameter     string
	Providers     []string
	Required      bool
	Value         string
	PortParameter string
}

// Address formats either a resolved endpoint or its CLI placeholder.
func (r InstanceReference) Address(host, port string) string {
	switch r.Value {
	case "host_port":
		return host + ":" + port
	case "http_url":
		return "http://" + host + ":" + port
	default:
		return host
	}
}

// ServicePort evaluates the internal listener using the renderer's input rules.
func (i InstanceInfo) ServicePort(overrides map[string]any) (int64, error) {
	if i.portField == nil {
		if i.port == 0 {
			return 0, errors.New("instance has no service port")
		}
		return i.port, nil
	}
	raw, supplied := overrides[i.ServicePortParameter]
	port, err := i.portField.integerValue(raw, supplied)
	if err != nil {
		return 0, fmt.Errorf("invalid internal port parameter %q: %w", i.ServicePortParameter, err)
	}
	return port, nil
}

// The embedded catalog is immutable. Validate every provider after indexing
// all declarations so neither directory nor bundle order affects resolution.
var instanceCatalog = sync.OnceValues(func() (map[string]InstanceInfo, error) {
	ids, err := List("")
	if err != nil {
		return nil, err
	}
	catalog := make(map[string]InstanceInfo)
	for _, id := range ids {
		loaded, err := Load(id, "")
		if err != nil {
			return nil, err
		}
		config := loaded.config
		loaded.Close()
		if config.Instance == nil {
			continue
		}
		info, err := instanceInfo(config)
		if err != nil {
			return nil, fmt.Errorf("preset %q: %w", id, err)
		}
		catalog[id] = info
	}
	if err := validateProviders(catalog); err != nil {
		return nil, err
	}
	return catalog, nil
})

func validateProviders(catalog map[string]InstanceInfo) error {
	for _, id := range slices.Sorted(maps.Keys(catalog)) {
		for _, provider := range catalog[id].Reference.Providers {
			target, ok := catalog[provider]
			if !ok || target.Reference.Parameter != "" || target.port == 0 && target.ServicePortParameter == "" {
				return fmt.Errorf("preset %q: instance.reference.providers must name direct service endpoints", id)
			}
		}
	}
	return nil
}

// BuiltinInstance returns a copy so callers cannot mutate the shared catalog.
func BuiltinInstance(id string) (InstanceInfo, error) {
	catalog, err := instanceCatalog()
	info := catalog[id]
	info.Reference.Providers = slices.Clone(info.Reference.Providers)
	return info, err
}

// InstanceConsumers lists named presets that can reference this provider.
func InstanceConsumers(provider string) []string {
	catalog, _ := instanceCatalog()
	var ids []string
	for id, info := range catalog {
		if slices.Contains(info.Reference.Providers, provider) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func instanceInfo(m manifest) (InstanceInfo, error) {
	d := m.Instance
	info := InstanceInfo{Storage: d.Storage, ServicePortParameter: d.ServicePortParameter}
	if d.Storage != "data" && d.Storage != "none" {
		return info, errors.New("instance.storage must be data or none")
	}
	if d.ServicePort.Kind != 0 {
		if d.ServicePortParameter != "" || !decodeInteger(d.ServicePort, &info.port) || info.port < 1 || info.port > 65535 {
			return info, errors.New("instance.service_port must be a single internal port between 1 and 65535")
		}
	}
	if key := d.ServicePortParameter; key != "" {
		field := m.Parameters[key]
		info.portField = &field
		if key == "port" || !templateKey.MatchString(key) || !validPortField(field) {
			return info, errors.New("instance.service_port_parameter must name a non-secret internal port with a default")
		}
	}
	ref := d.Reference
	if ref == nil {
		return info, nil
	}
	if info.port != 0 || info.ServicePortParameter != "" {
		return info, errors.New("instance.reference cannot also provide a service port")
	}
	if p := m.Parameters[ref.Parameter]; p.Type != "string" || p.Secret || !templateKey.MatchString(ref.Parameter) {
		return info, errors.New("instance.reference.parameter must name a non-secret string")
	}
	var required bool
	if ref.Required.ShortTag() != "!!bool" || ref.Required.Decode(&required) != nil {
		return info, errors.New("instance.reference.required must be a boolean")
	}
	if len(ref.Providers) == 0 {
		return info, errors.New("instance.reference.providers must not be empty")
	}
	for n, id := range ref.Providers {
		if !ValidID(id) || id == m.ID || slices.Contains(ref.Providers[:n], id) {
			return info, errors.New("instance.reference.providers must name distinct other presets")
		}
	}
	switch ref.Value {
	case "host":
		if ref.PortParameter == "port" || !templateKey.MatchString(ref.PortParameter) || !validPortField(m.Parameters[ref.PortParameter]) {
			return info, errors.New("instance.reference.port_parameter must name a non-secret port")
		}
	case "host_port", "http_url":
		if ref.PortParameter != "" {
			return info, errors.New("instance.reference.port_parameter requires a host reference")
		}
	default:
		return info, errors.New("invalid instance.reference.value")
	}
	info.Reference = InstanceReference{
		Parameter: ref.Parameter, Providers: ref.Providers, Required: required,
		Value: ref.Value, PortParameter: ref.PortParameter,
	}
	return info, nil
}

func validPortField(p parameter) bool {
	min, max, err := p.integerBounds()
	if p.Type != "integer" || p.Secret || err != nil || min < 1 || max > 65535 || p.Max.Kind == 0 || p.Default.Kind == 0 {
		return false
	}
	_, err = p.integerValue(nil, false)
	return err == nil
}
