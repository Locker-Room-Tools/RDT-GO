package add

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"rdt/internal/preset"
)

type MountKind string

const (
	VolumeMount MountKind = "volume"
	BindMount   MountKind = "bind"
)

// DataMount selects a Compose volume key or a literal bind source.
type DataMount struct {
	Kind   MountKind `json:"kind"`
	Source string    `json:"source"`
}

// SupportsDataMount reports whether this preset has a configurable data mount.
func SupportsDataMount(loaded *preset.Loaded) bool {
	return loaded.IsBuiltin() && (loaded.ID() == "postgres" || loaded.ID() == "redis")
}

var composeVolumeKey = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

func (mount DataMount) validate(loaded *preset.Loaded) error {
	if mount == (DataMount{}) {
		return nil
	}
	if !SupportsDataMount(loaded) {
		return errors.New("data mounts can only be selected for the built-in postgres and redis presets")
	}
	switch mount.Kind {
	case VolumeMount:
		if !composeVolumeKey.MatchString(mount.Source) {
			return errors.New("a named data volume requires a Compose key using letters, digits, dots, underscores or hyphens")
		}
	case BindMount:
		if strings.TrimSpace(mount.Source) == "" || !utf8.ValidString(mount.Source) || strings.ContainsFunc(mount.Source, unicode.IsControl) {
			return errors.New("a bind mount requires a non-empty host path without control characters")
		}
	default:
		return errors.New("unknown data mount type")
	}
	return nil
}

func selectDataMount(fragment []byte, mount DataMount, reuse bool) ([]byte, error) {
	root, err := validateFragment(fragment)
	if err != nil {
		return nil, err
	}
	services, err := lookup(root, "services")
	if err != nil {
		return nil, err
	}
	mounts, err := lookup(services.Content[1], "volumes")
	if err != nil {
		return nil, err
	}
	volumes, err := lookup(root, "volumes")
	if err != nil {
		return nil, err
	}
	if mounts == nil || mounts.Kind != yaml.SequenceNode || len(mounts.Content) != 1 ||
		volumes == nil || len(volumes.Content) != 2 {
		return nil, errors.New("expected a single preset data volume")
	}
	name, target, ok := strings.Cut(mounts.Content[0].Value, ":")
	if !ok || name != volumes.Content[0].Value || !strings.HasPrefix(target, "/") || strings.Contains(target, ":") {
		return nil, errors.New("expected a preset data volume with a container path")
	}

	// Compose interpolates YAML values, including literal dollars in bind paths.
	source := strings.ReplaceAll(mount.Source, "$", "$$")
	mounts.Content[0] = &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
		yamlString("type"), yamlString(string(mount.Kind)),
		yamlString("source"), yamlString(source),
		yamlString("target"), yamlString(target),
	}}
	if mount.Kind == VolumeMount && !reuse {
		volumes.Content[0] = yamlString(mount.Source)
	} else {
		for i := 0; i < len(root.Content); i += 2 {
			if root.Content[i+1] == volumes {
				root.Content = slices.Delete(root.Content, i, i+2)
				break
			}
		}
	}
	return yaml.Marshal(root)
}
