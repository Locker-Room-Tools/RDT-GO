package add

import (
	"errors"
	"strings"

	"github.com/compose-spec/compose-go/v2/format"
	"go.yaml.in/yaml/v3"
)

// Check the rendered service before adding the dependency chosen in the bundle.
// Standalone templates and built-ins keep their existing resource contracts.
func checkLocalInstance(request PresetRequest, fragment, service *yaml.Node) error {
	for i := 0; i < len(fragment.Content); i += 2 {
		switch fragment.Content[i].Value {
		case "services", "volumes":
		default:
			return errors.New("local named presets support only services and instance data volumes")
		}
	}
	var fields map[string]any
	if err := service.Decode(&fields); err != nil {
		return errors.New("cannot inspect local named service")
	}
	for _, key := range []string{
		"depends_on", "links", "external_links", "extends", "volumes_from",
		"container_name", "hostname", "networks", "network_mode", "extra_hosts",
		"pid", "ipc", "uts", "env_file", "configs", "secrets", "models", "build", "profiles", "provider",
	} {
		if _, ok := fields[key]; ok {
			return errors.New("local named services cannot declare " + key)
		}
	}
	info := request.instances.Lookup(request.ID)
	if info.HasEndpoint() && !hasStartupHealthcheck(fields) {
		return errors.New("local named providers require an enabled healthcheck with a test")
	}
	// A key without an explicit value inherits the caller's environment.
	switch env := fields["environment"].(type) {
	case map[string]any:
		for _, value := range env {
			if value == nil {
				return errors.New("local named environment variables require explicit values")
			}
		}
	case []any:
		for _, entry := range env {
			value, _ := entry.(string)
			if !strings.Contains(value, "=") {
				return errors.New("local named environment variables require explicit values")
			}
		}
	}
	if info.Storage == "data" {
		mounts, _ := fields["volumes"].([]any)
		if len(mounts) != 1 || !localDataMount(mounts[0], request.Name+"-data") {
			return errors.New("local named storage must mount only its own instance data volume")
		}
	}
	return nil
}

func localDataMount(value any, volume string) bool {
	switch mount := value.(type) {
	case string:
		parsed, err := format.ParseVolume(mount)
		return err == nil && parsed.Type == "volume" && parsed.Source == volume && parsed.Target != ""
	case map[string]any:
		target, _ := mount["target"].(string)
		return mount["type"] == "volume" && mount["source"] == volume && target != ""
	default:
		return false
	}
}
