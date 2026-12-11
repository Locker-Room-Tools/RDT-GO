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

var dataTargets = map[string]string{
	"postgres":      "/var/lib/postgresql/data",
	"redis":         "/data",
	"mysql":         "/var/lib/mysql",
	"mariadb":       "/var/lib/mysql",
	"mongodb":       "/data/db",
	"valkey":        "/data",
	"mssql":         "/var/opt/mssql",
	"oracle":        "/opt/oracle/oradata",
	"cassandra":     "/var/lib/cassandra",
	"elasticsearch": "/usr/share/elasticsearch/data",
	"opensearch":    "/usr/share/opensearch/data",
	"kafka":         "/var/lib/kafka/data",
	"grafana":       "/var/lib/grafana",
	"seq":           "/data",
	"influxdb":      "/var/lib/influxdb2",
	"zookeeper":     "/data",
	"prometheus":    "/prometheus",
	"rabbitmq":      "/var/lib/rabbitmq",
}

// SupportsDataMount reports whether this preset has a configurable data mount.
func SupportsDataMount(loaded *preset.Loaded) bool {
	return loaded.IsBuiltin() && dataTargets[loaded.ID()] != ""
}

var composeVolumeKey = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

func (mount DataMount) validate(loaded *preset.Loaded) error {
	if mount == (DataMount{}) {
		return nil
	}
	if !SupportsDataMount(loaded) {
		return errors.New("data mounts can only be selected for the built-in presets with a configurable data target")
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

func selectDataMount(fragment []byte, target string, mount DataMount, reuse bool) ([]byte, error) {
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
	invalid := errors.New("expected a unique named data volume at the preset target")
	if mounts == nil || mounts.Kind != yaml.SequenceNode || volumes == nil || volumes.Kind != yaml.MappingNode {
		return nil, invalid
	}
	index := -1
	var name string
	for i, entry := range mounts.Content {
		if entry.Kind == yaml.MappingNode {
			path, err := lookup(entry, "target")
			if err != nil || path == nil || path.Value == target {
				return nil, invalid
			}
			continue
		}
		source, path, _ := strings.Cut(entry.Value, ":")
		dest, _, opts := strings.Cut(path, ":")
		if dest != target {
			continue
		}
		if index >= 0 || opts || !composeVolumeKey.MatchString(source) {
			return nil, invalid
		}
		index, name = i, source
	}
	definition, err := lookup(volumes, name)
	if index < 0 || err != nil || definition == nil {
		return nil, invalid
	}
	key := slices.Index(volumes.Content, definition) - 1
	if key < 0 {
		return nil, invalid
	}
	// Compose interpolates YAML values, including literal dollars in bind paths.
	source := strings.ReplaceAll(mount.Source, "$", "$$")
	mounts.Content[index] = &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
		yamlString("type"), yamlString(string(mount.Kind)),
		yamlString("source"), yamlString(source),
		yamlString("target"), yamlString(target),
	}}
	if mount.Kind == VolumeMount && !reuse {
		if mount.Source != name {
			existing, err := lookup(volumes, mount.Source)
			if err != nil || existing != nil {
				return nil, errors.New("data volume conflicts with another preset mount")
			}
		}
		volumes.Content[key] = yamlString(mount.Source)
	} else if len(volumes.Content) > 2 {
		volumes.Content = slices.Delete(volumes.Content, key, key+2)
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

func maskedDataVolumeEdits(original []byte, root, addition *yaml.Node) ([]composeEdit, error) {
	volumes, err := lookup(root, "volumes")
	if err != nil || volumes == nil {
		return nil, err
	}
	sectionIndex := slices.Index(root.Content, volumes)
	if sectionIndex < 0 {
		return nil, nil
	}
	if volumes.Tag == "!reset" {
		emptyMap := volumes.Kind == yaml.MappingNode && len(volumes.Content) == 0
		plainNull := volumes.Kind == yaml.ScalarNode && volumes.Style == yaml.TaggedStyle &&
			slices.Contains([]string{"", "null", "Null", "NULL", "~"}, volumes.Value)
		if !emptyMap && !plainNull {
			return nil, nil
		}
		if volumes.Anchor != "" && referencesAnchor(root, volumes) {
			return nil, errors.New("cannot safely edit a shared volumes override")
		}
		// Keep all other base volume keys masked when adding the selected key.
		fresh := &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle, Tag: "!override", Content: addition.Content}
		return overrideValueEdits(original, sectionIndex, root.Content[sectionIndex-1], fresh, root)
	}
	if volumes.Kind != yaml.MappingNode {
		return nil, nil
	}

	key := addition.Content[0]
	old, err := lookup(volumes, key.Value)
	if err != nil {
		return nil, err
	}
	if old == nil && volumes.Tag != "!override" || old != nil && dereference(old).Tag != "!reset" {
		return nil, nil
	}
	if volumes.Anchor != "" && referencesAnchor(root, volumes) {
		return nil, errors.New("cannot safely edit a shared volumes override")
	}
	if old == nil {
		edit, err := insertEntries(original, volumes, addition)
		if err != nil {
			return nil, err
		}
		return []composeEdit{edit}, nil
	}
	index := slices.Index(volumes.Content, old)
	if index < 0 || (old.Anchor != "" && referencesAnchor(root, old)) {
		return nil, errors.New("cannot safely replace an inherited or shared volume reset")
	}
	// A plain mapping would merge the base volume's fields back in.
	fresh := &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle, Tag: "!override"}
	return overrideValueEdits(original, index, key, fresh, volumes, root)
}
