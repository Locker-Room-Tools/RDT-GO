package add

import (
	"errors"
	"fmt"
	"io"

	"github.com/compose-spec/compose-go/v2/loader"
	"github.com/compose-spec/compose-go/v2/types"
	"go.yaml.in/yaml/v3"

	"rdt/internal/preset"
)

const maxBundleBytes = 64 * 1024

// ParseBundle reads the base requests of a version 1 or 2 YAML bundle.
func ParseBundle(input io.Reader) ([]PresetRequest, error) {
	return ParseBundleWithProfile(input, "")
}

// ParseBundleWithProfile reads a bundle and overlays one explicitly selected profile.
func ParseBundleWithProfile(input io.Reader, profile string) ([]PresetRequest, error) {
	return ParseCatalogBundle(input, profile, "")
}

// ParseCatalogBundle uses the selected source for all profiles and rendering.
func ParseCatalogBundle(input io.Reader, profile, dir string) ([]PresetRequest, error) {
	return parseBundle(input, profile, make(BundleProfiles), dir)
}

// ParseBundleDraft retains the base requests and all profile overrides for editing.
func ParseBundleDraft(input io.Reader) ([]PresetRequest, BundleProfiles, error) {
	return ParseCatalogDraft(input, "")
}

// ParseCatalogDraft validates the selected catalog without retaining a stale
// snapshot when the user edits or previews the draft later.
func ParseCatalogDraft(input io.Reader, dir string) ([]PresetRequest, BundleProfiles, error) {
	profiles := make(BundleProfiles)
	requests, err := parseBundle(input, "", profiles, dir)
	for i := range requests {
		requests[i].instances = nil
	}
	if err != nil {
		return nil, nil, err
	}
	return requests, profiles, nil
}

func parseBundle(input io.Reader, profile string, available BundleProfiles, dir string) ([]PresetRequest, error) {
	data, err := io.ReadAll(io.LimitReader(input, maxBundleBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read bundle: %w", err)
	}
	if len(data) > maxBundleBytes {
		return nil, errors.New("bundle exceeds 64 KiB")
	}

	root, err := parseMapping(data)
	if err != nil {
		// YAML parser errors can quote user-provided values.
		return nil, errors.New("invalid bundle YAML")
	}
	if root == nil || root.Tag != "!!map" {
		return nil, errors.New("bundle needs a YAML mapping")
	}
	var version *yaml.Node
	var entries *yaml.Node
	var profiles *yaml.Node
	if err := eachEntry(root, func(key, value *yaml.Node) error {
		switch key.Value {
		case "format_version":
			version = value
		case "presets":
			entries = value
		case "profiles":
			profiles = value
		default:
			return fmt.Errorf("unknown bundle key at line %d", key.Line)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var number int64
	if version == nil || version.Tag != "!!int" || version.Decode(&number) != nil || (number != 1 && number != 2) {
		return nil, errors.New("bundle format_version must be 1 or 2")
	}
	if number == 1 && (profiles != nil || profile != "") {
		return nil, errors.New("bundle profiles require format_version 2")
	}
	if entries == nil || entries.Tag != "!!seq" || len(entries.Content) == 0 {
		return nil, errors.New("bundle presets must be a non-empty list")
	}

	requests := make([]PresetRequest, 0, len(entries.Content))
	seen := make(map[string]bool)
	for index, item := range entries.Content {
		request, err := bundleRequest(item, number == 2)
		if err != nil {
			return nil, fmt.Errorf("bundle preset %d: %w", index+1, err)
		}
		key := request.ID
		if number == 2 {
			key = request.Name
		}
		if seen[key] {
			if number == 2 {
				return nil, fmt.Errorf("bundle preset %d repeats an instance name", index+1)
			}
			return nil, fmt.Errorf("bundle preset %d repeats a preset ID", index+1)
		}
		seen[key] = true
		requests = append(requests, request)
	}
	if number == 2 && (profiles != nil || dir != "") {
		var err error
		requests, err = withInstanceCatalog(requests, dir)
		if err != nil {
			return nil, err
		}
	}
	if profiles != nil {
		if err := available.read(requests, profiles); err != nil {
			return nil, err
		}
	}
	if dir == "" {
		for i := range requests {
			requests[i].instances = nil
		}
	}
	return available.Select(requests, profile)
}

func bundleRequest(item *yaml.Node, named bool) (PresetRequest, error) {
	if item.Tag != "!!map" {
		return PresetRequest{}, errors.New("expected a preset mapping")
	}
	var request PresetRequest
	err := eachEntry(item, func(key, value *yaml.Node) error {
		if !named && (key.Value == "name" || key.Value == "references") {
			return fmt.Errorf("unknown preset key at line %d", key.Line)
		}
		switch key.Value {
		case "id":
			if value.Kind != yaml.ScalarNode || value.Tag != "!!str" {
				return errors.New("id must be a non-empty string")
			}
			request.ID = value.Value
		case "name":
			if value.Kind != yaml.ScalarNode || value.Tag != "!!str" || !preset.ValidInstanceName(value.Value) {
				return errors.New("name must be a lowercase instance name of up to 63 characters")
			}
			request.Name = value.Value
		case "references":
			if value.Tag != "!!map" {
				return errors.New("references must be a mapping")
			}
			request.References = make(map[string]string)
			return eachEntry(value, func(key, value *yaml.Node) error {
				if key.Tag != "!!str" || value.Kind != yaml.ScalarNode || value.Tag != "!!str" || !preset.ValidInstanceName(value.Value) {
					return fmt.Errorf("reference at line %d needs a string key and an instance name", key.Line)
				}
				request.References[key.Value] = value.Value
				return nil
			})
		case "params":
			var err error
			request.Overrides, err = bundleParameters(value)
			return err
		default:
			return fmt.Errorf("unknown preset key at line %d", key.Line)
		}
		return nil
	})
	if err != nil {
		return PresetRequest{}, err
	}
	if request.ID == "" {
		return PresetRequest{}, errors.New("id must be a non-empty string")
	}
	if named && request.Name == "" {
		return PresetRequest{}, errors.New("name is required for a version 2 bundle")
	}
	return request, nil
}

func bundleParameters(value *yaml.Node) (map[string]any, error) {
	if value.Tag != "!!map" {
		return nil, errors.New("params must be a mapping")
	}
	params := make(map[string]any)
	err := eachEntry(value, func(key, value *yaml.Node) error {
		if key.Tag == "!!str" && value.Kind == yaml.ScalarNode {
			switch value.Tag {
			case "!!str":
				params[key.Value] = value.Value
				return nil
			case "!!int":
				var number int64
				if err := value.Decode(&number); err == nil {
					params[key.Value] = number
					return nil
				}
			case "!!bool":
				var boolean bool
				if err := value.Decode(&boolean); err == nil {
					params[key.Value] = boolean
					return nil
				}
			}
		}
		return fmt.Errorf("parameter at line %d needs a string key and a string, integer or boolean value", key.Line)
	})
	return params, err
}

// RunBundle uses the batch planner with reference validation for a parsed bundle.
func RunBundle(paths ComposeFiles, presetDir string, requests []PresetRequest, dryRun bool) (ChangeResult, error) {
	return runBatch(paths, presetDir, requests, dryRun, true)
}

// ValidateBundle checks a bundle in isolation without opening a Compose project.
func ValidateBundle(presetDir string, requests []PresetRequest) error {
	if len(requests) == 0 {
		return &Failure{Kind: InputFailure, Err: errors.New("supply at least one preset")}
	}
	var project composeProject
	_, err := project.planBatch(presetDir, requests, Options{}, true)
	return err
}

func (project composeProject) checkBundleReferences(merged []byte) error {
	model, err := project.model(merged)
	if err != nil {
		return fmt.Errorf("read bundle Compose model: %w", err)
	}
	if model["include"] != nil {
		return errors.New("bundles require Compose files without include")
	}
	referenceServices := make(map[string]any)
	services, _ := model["services"].(map[string]any)
	for name, definition := range services {
		service, _ := definition.(map[string]any)
		if service["extends"] != nil {
			return errors.New("bundles require Compose services without extends")
		}

		// Decode only reference fields so unresolved scalars such as published ports stay opaque.
		references := map[string]any{"image": "scratch"}
		for _, key := range []string{"depends_on", "networks", "network_mode", "volumes", "secrets", "configs", "models"} {
			if value, ok := service[key]; ok {
				references[key] = value
			}
		}
		if build, ok := service["build"].(map[string]any); ok {
			references["build"] = map[string]any{"additional_contexts": build["additional_contexts"], "secrets": build["secrets"]}
		}
		referenceServices[name] = references
	}
	referenceModel := map[string]any{"services": referenceServices}
	for _, key := range []string{"networks", "volumes", "secrets", "configs", "models"} {
		definitions, _ := model[key].(map[string]any)
		resources := make(map[string]any, len(definitions))
		for name := range definitions {
			resources[name] = map[string]any{"external": true}
		}
		referenceModel[key] = resources
	}
	options := &loader.Options{SkipResolveEnvironment: true, SkipResolveLabels: true}
	options.SetProjectName("rdt", true)
	if _, err := loader.ModelToProject(referenceModel, options, types.ConfigDetails{}); err != nil {
		return fmt.Errorf("validate bundle Compose references: %w", err)
	}
	return nil
}
