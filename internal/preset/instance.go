package preset

import (
	"errors"
	"fmt"
)

// ValidInstanceName reports whether name can identify a service, volume, and artifact directory.
func ValidInstanceName(name string) bool {
	return presetID.MatchString(name) && hostnameLabel.MatchString(name)
}

// SupportsInstances reports whether a built-in preset supports named instances.
func SupportsInstances(id string) bool {
	switch id {
	case "postgres", "pgadmin", "mysql", "mariadb", "phpmyadmin", "prometheus", "grafana",
		"redis", "valkey", "mongodb", "mongo-express", "rabbitmq", "kafka", "kafka-ui":
		return true
	default:
		return false
	}
}

// LoadInstance opens a built-in preset whose templates support named instances.
func LoadInstance(id, dir, name string) (*Loaded, error) {
	if !ValidInstanceName(name) {
		return nil, errors.New("invalid preset instance name")
	}
	if dir != "" {
		return nil, errors.New("named instances require the built-in preset catalog")
	}
	if !SupportsInstances(id) {
		return nil, fmt.Errorf("preset %q does not support named instances", id)
	}
	loaded, err := Load(id, dir)
	if err != nil {
		return nil, err
	}
	loaded.instance = name
	return loaded, nil
}

// ServiceName is the service key expected by built-in preset port selection.
func (p *Loaded) ServiceName() string {
	if p.instance != "" {
		return p.instance
	}
	return p.ID()
}
