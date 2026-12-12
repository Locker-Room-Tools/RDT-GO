package add

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"go.yaml.in/yaml/v3"

	"rdt/internal/preset"
)

func applyBundleProfile(requests []PresetRequest, profiles *yaml.Node, selected string) error {
	if profiles == nil {
		return errors.New("unknown bundle profile")
	}
	if profiles.Tag != "!!map" {
		return errors.New("bundle profiles must be a mapping")
	}
	instances := make(map[string]*PresetRequest, len(requests))
	for i := range requests {
		instances[requests[i].Name] = &requests[i]
	}

	// Named bundles use the built-in catalog, so profile keys can be checked
	// even when their profile is inactive.
	parameters := make(map[string][]preset.ParameterInfo)
	found := selected == ""
	err := eachEntry(profiles, func(profile, targets *yaml.Node) error {
		if profile.Tag != "!!str" || !preset.ValidInstanceName(profile.Value) {
			return fmt.Errorf("invalid bundle profile name at line %d", profile.Line)
		}
		if targets.Tag != "!!map" {
			return fmt.Errorf("bundle profile at line %d must be a mapping of instances", profile.Line)
		}
		active := profile.Value == selected
		found = found || active
		return eachEntry(targets, func(target, values *yaml.Node) error {
			request := instances[target.Value]
			if target.Tag != "!!str" || request == nil {
				return fmt.Errorf("unknown bundle profile target at line %d", target.Line)
			}
			overrides, err := bundleParameters(values)
			if err != nil {
				return fmt.Errorf("bundle profile target at line %d: %w", target.Line, err)
			}
			fields, ok := parameters[request.ID]
			if !ok {
				fields, err = preset.Describe(request.ID, "")
				if err != nil {
					return fmt.Errorf("cannot describe the bundle profile target at line %d", target.Line)
				}
				parameters[request.ID] = fields
			}
			for _, key := range slices.Sorted(maps.Keys(overrides)) {
				if !slices.ContainsFunc(fields, func(field preset.ParameterInfo) bool { return field.Name == key }) {
					return fmt.Errorf("unknown bundle profile parameter at line %d", target.Line)
				}
				if _, linked := request.References[key]; linked {
					return fmt.Errorf("bundle profile cannot override a reference at line %d", target.Line)
				}
			}
			if active {
				if request.Overrides == nil {
					request.Overrides = overrides
				} else {
					maps.Copy(request.Overrides, overrides)
				}
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	if !found {
		return errors.New("unknown bundle profile")
	}
	return nil
}
