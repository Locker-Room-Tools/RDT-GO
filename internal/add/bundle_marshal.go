package add

import (
	"bytes"
	"errors"
	"fmt"

	"go.yaml.in/yaml/v3"
)

type bundleDocument struct {
	Version  int                  `yaml:"format_version"`
	Presets  []bundleDocumentItem `yaml:"presets"`
	Profiles BundleProfiles       `yaml:"profiles,omitempty"`
}

type bundleDocumentItem struct {
	ID         string            `yaml:"id"`
	Name       string            `yaml:"name,omitempty"`
	Params     map[string]any    `yaml:"params,omitempty"`
	References map[string]string `yaml:"references,omitempty"`
}

// MarshalBundle validates and encodes a standalone bundle for the built-in catalog.
func MarshalBundle(requests []PresetRequest) ([]byte, error) {
	return MarshalCatalogBundle("", requests)
}

// MarshalCatalogBundle validates a standalone bundle for the selected catalog and
// encodes it in request order. Unrepresentable settings and secrets are rejected.
func MarshalCatalogBundle(presetDir string, requests []PresetRequest) ([]byte, error) {
	return MarshalBundleDraft(presetDir, requests, nil)
}

// MarshalBundleDraft saves base values and profiles separately, regardless of the preview selection.
func MarshalBundleDraft(presetDir string, requests []PresetRequest, profiles BundleProfiles) ([]byte, error) {
	if len(requests) == 0 {
		return nil, errors.New("add at least one preset before saving a bundle")
	}
	requests, err := withInstanceCatalog(requests, presetDir)
	if err != nil {
		return nil, err
	}
	doc := bundleDocument{Version: 1, Profiles: profiles, Presets: make([]bundleDocumentItem, 0, len(requests))}
	for i, request := range requests {
		if request.AutoPort {
			return nil, fmt.Errorf("bundle preset %d uses automatic ports, which can only be set when applying a bundle", i+1)
		}
		if request.Name != "" || len(request.References) != 0 {
			doc.Version = 2
		}
		loaded, err := loadBatchPreset(request, presetDir)
		if err != nil {
			return nil, fmt.Errorf("bundle preset %d: %w", i+1, err)
		}
		params, err := loaded.PublicParameters(request.Overrides)
		if err == nil {
			for _, targets := range profiles {
				if values, ok := targets[request.Name]; ok {
					if _, err = loaded.PublicParameters(values); err != nil {
						break
					}
				}
			}
		}
		loaded.Close()
		if err != nil {
			return nil, fmt.Errorf("bundle preset %d: %w", i+1, err)
		}
		doc.Presets = append(doc.Presets, bundleDocumentItem{
			ID: request.ID, Name: request.Name, Params: params, References: request.References,
		})
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		return nil, errors.New("cannot encode bundle YAML")
	}
	parsed, err := ParseCatalogBundle(bytes.NewReader(data), "", presetDir)
	if err != nil {
		return nil, err
	}
	for i := range parsed {
		parsed[i].CatalogDir = requests[i].CatalogDir
	}
	if err := ValidateBundle(presetDir, parsed); err != nil {
		return nil, err
	}
	return data, nil
}
