package preset

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

type catalog struct {
	source fs.FS
	local  *os.Root
}

func openCatalog(dir string) (catalog, error) {
	if dir == "" {
		source, err := fs.Sub(builtin, "builtin")
		return catalog{source: source}, err
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return catalog{}, errors.New("cannot open preset catalog")
	}
	return catalog{source: root.FS(), local: root}, nil
}

func (c catalog) close() {
	if c.local != nil {
		_ = c.local.Close()
	}
}

// UnknownPreset distinguishes an absent ID from an unreadable catalog or manifest.
type UnknownPreset struct {
	ID  string
	Dir string
}

func (e *UnknownPreset) Error() string {
	if e.Dir == "" {
		return fmt.Sprintf("preset %q: cannot read preset.yaml", e.ID)
	}
	return fmt.Sprintf("preset %q: cannot open preset directory", e.ID)
}

func (c catalog) open(id string) (fs.FS, func(), error) {
	if c.local == nil {
		source, err := fs.Sub(c.source, id)
		if err != nil {
			return nil, nil, fmt.Errorf("preset %q: not found in embedded catalog", id)
		}
		return source, func() {}, nil
	}

	// Root the source at the individual preset so its files cannot resolve into a sibling.
	root, err := c.local.OpenRoot(id)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, &UnknownPreset{ID: id, Dir: c.local.Name()}
	}
	if err != nil {
		return nil, nil, fmt.Errorf("preset %q: cannot open preset directory", id)
	}
	return root.FS(), func() { _ = root.Close() }, nil
}

// ValidID reports whether id is a valid local preset directory name.
func ValidID(id string) bool {
	return presetID.MatchString(id) && filepath.IsLocal(id)
}

func openPreset(id, dir string) (fs.FS, func(), error) {
	if !ValidID(id) {
		return nil, nil, errors.New("invalid preset ID")
	}

	c, err := openCatalog(dir)
	if err != nil {
		return nil, nil, err
	}
	source, closeSource, err := c.open(id)
	if err != nil {
		c.close()
		return nil, nil, err
	}
	return source, func() {
		closeSource()
		c.close()
	}, nil
}

// List returns the sorted IDs of directories containing a regular preset.yaml.
func List(dir string) ([]string, error) {
	c, err := openCatalog(dir)
	if err != nil {
		return nil, err
	}
	defer c.close()

	entries, err := fs.ReadDir(c.source, ".")
	if err != nil {
		return nil, errors.New("cannot read preset catalog")
	}

	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		id := entry.Name()
		if !ValidID(id) || !(entry.IsDir() || entry.Type()&fs.ModeSymlink != 0) {
			continue
		}

		source, closePreset, err := c.open(id)
		if err != nil {
			continue
		}
		info, err := fs.Stat(source, "preset.yaml")
		closePreset()
		if err == nil && info.Mode().IsRegular() {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// ParameterInfo contains displayable parameter metadata. Secret values are omitted.
type ParameterInfo struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Required   bool   `json:"required"`
	Secret     bool   `json:"secret"`
	HasDefault bool   `json:"has_default"`
	Default    any    `json:"default,omitempty"`
	Min        *int64 `json:"min,omitempty"`
	Max        *int64 `json:"max,omitempty"`
}

// Describe reads a manifest without rendering its templates or requiring parameter values.
func Describe(id, dir string) ([]ParameterInfo, error) {
	p, err := Load(id, dir)
	if err != nil {
		return nil, err
	}
	defer p.Close()

	return p.Describe()
}

// Describe inspects the loaded manifest without rendering templates.
func (p *Loaded) Describe() ([]ParameterInfo, error) {
	config, id := p.config, p.config.ID

	parameters := make([]ParameterInfo, 0, len(config.Parameters))
	for _, name := range slices.Sorted(maps.Keys(config.Parameters)) {
		p := config.Parameters[name]
		if !templateKey.MatchString(name) {
			return nil, fmt.Errorf("preset %q: invalid parameter name in preset.yaml", id)
		}
		switch p.Type {
		case "string", "boolean", "integer":
		default:
			return nil, fmt.Errorf("preset %q: parameter %q has an invalid type", id, name)
		}

		info := ParameterInfo{
			Name:       name,
			Type:       p.Type,
			Required:   p.Required && p.Default.Kind == 0,
			Secret:     p.Secret,
			HasDefault: p.Default.Kind != 0,
		}
		if info.HasDefault {
			value, err := p.value(nil, false)
			if err != nil {
				return nil, fmt.Errorf("preset %q: parameter %q %w", id, name, err)
			}
			if !p.Secret {
				info.Default = value
			}
		}

		if p.Type == "integer" {
			min, max, err := p.integerBounds()
			if err != nil {
				return nil, fmt.Errorf("preset %q: parameter %q %w", id, name, err)
			}
			if !info.HasDefault && p.checkIntegerBounds(0, min, max) != nil {
				info.Required = true
			}
			if !p.Secret {
				if p.Min.Kind != 0 {
					info.Min = &min
				}
				if p.Max.Kind != 0 {
					info.Max = &max
				}
			}
		}
		parameters = append(parameters, info)
	}
	return parameters, nil
}
