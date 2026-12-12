package preset

import (
	"errors"
	"fmt"
)

// ValidInstanceName reports whether name can identify a service, volume, and artifact directory.
func ValidInstanceName(name string) bool {
	return presetID.MatchString(name) && hostnameLabel.MatchString(name)
}

// Describe returns the schema used to validate profile overrides.
func (c *InstanceCatalog) Describe(id string) ([]ParameterInfo, error) {
	config, ok := c.definitions[id]
	if !ok {
		return nil, fmt.Errorf("preset %q does not support named instances in the selected catalog", id)
	}
	return (&Loaded{config: config}).Describe()
}

// Load opens the preset's rooted template source using its validated manifest.
func (c *InstanceCatalog) Load(id, name string) (*Loaded, error) {
	if !ValidInstanceName(name) {
		return nil, errors.New("invalid preset instance name")
	}
	config, ok := c.definitions[id]
	if !ok {
		return nil, fmt.Errorf("preset %q does not support named instances in the selected catalog", id)
	}
	source, closePreset, err := openPreset(id, c.dir)
	if err != nil {
		return nil, err
	}
	return &Loaded{source: source, config: config, instance: name, builtin: c.dir == "", close: closePreset}, nil
}

// ServiceName is the service key expected by built-in preset port selection.
func (p *Loaded) ServiceName() string {
	if p.instance != "" {
		return p.instance
	}
	return p.ID()
}
