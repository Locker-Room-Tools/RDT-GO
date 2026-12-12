package preset

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// ValidateCatalog checks local manifests and template sources without rendering
// presets, so required parameters and project state are unnecessary.
func ValidateCatalog(dir string) ([]string, error) {
	if dir == "" {
		return nil, errors.New("catalog directory is required")
	}
	c, err := openCatalog(dir)
	if err != nil {
		return nil, err
	}
	defer c.close()

	entries, err := fs.ReadDir(c.source, ".")
	if err != nil {
		return nil, errors.New("cannot read preset catalog")
	}
	var ids []string
	instances := make(map[string]InstanceInfo)
	for _, entry := range entries {
		id := entry.Name()
		if entry.Type()&fs.ModeSymlink != 0 && presetID.MatchString(id) {
			return nil, fmt.Errorf("preset directory %q cannot be a symbolic link", id)
		}
		if !entry.IsDir() {
			continue
		}
		_, err := c.local.Lstat(filepath.Join(id, "preset.yaml"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("cannot inspect manifest for preset %q", id)
		}
		if !ValidID(id) {
			return nil, fmt.Errorf("invalid preset ID %q", id)
		}
		source, closePreset, err := c.open(id)
		if err != nil {
			return nil, err
		}
		err = validateCatalogPreset(source, id, instances)
		closePreset()
		if err != nil {
			return nil, fmt.Errorf("invalid catalog preset %q: %w", id, err)
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, errors.New("catalog must contain at least one preset directory with a preset.yaml manifest")
	}
	if err := validateProviders(instances); err != nil {
		return nil, err
	}
	return ids, nil
}

func validateCatalogPreset(source fs.FS, id string, instances map[string]InstanceInfo) error {
	config, err := readManifest(source, id)
	if err != nil {
		return err
	}
	if config.Instance != nil {
		instances[id] = config.named
	}
	loaded := Loaded{config: config}
	if _, err := loaded.Describe(); err != nil {
		return err
	}
	if err := validateTemplateSource(source, config.Compose); err != nil {
		return fmt.Errorf("invalid Compose template: %w", err)
	}
	for _, key := range slices.Sorted(maps.Keys(config.Files)) {
		if !templateKey.MatchString(key) {
			return errors.New("invalid file name in preset.yaml")
		}
		file := config.Files[key]
		if err := validateTemplateSource(source, file.Source); err != nil {
			return fmt.Errorf("file %q: %w", key, err)
		}
		if _, err := parseTemplate(file.Path, templateData{}); err != nil {
			return fmt.Errorf("output path for file %q: %w", key, err)
		}
		if !strings.Contains(file.Path, "{{") {
			if _, ok := outputPath(file.Path); !ok {
				return fmt.Errorf("invalid output path for file %q", key)
			}
		}
		if file.When != "" {
			if _, err := parseTemplate(file.When, templateData{}); err != nil {
				return fmt.Errorf("condition for file %q: %w", key, err)
			}
		}
	}
	return nil
}

func validateTemplateSource(source fs.FS, name string) error {
	data, err := readRegular(source, name)
	if err != nil {
		return err
	}
	_, err = parseTemplate(string(data), templateData{})
	return err
}
