package add

import (
	"fmt"
	"io"
	"maps"
	"slices"
)

// ValidatePresetScenarios renders the base and every named profile against
// the same catalog. Return only profile names, never rendered values.
func ValidatePresetScenarios(input io.Reader, dir, id string) ([]string, error) {
	profiles := make(BundleProfiles)
	base, err := parseBundle(input, "", profiles, dir)
	if err != nil {
		return nil, &Failure{Kind: InputFailure, Err: err}
	}
	if !slices.ContainsFunc(base, func(r PresetRequest) bool { return r.ID == id }) {
		return nil, &Failure{Kind: InputFailure, Err: fmt.Errorf("bundle does not include preset %q", id)}
	}
	if err := ValidateBundle(dir, base); err != nil {
		return nil, fmt.Errorf("base bundle: %w", err)
	}
	names := slices.Sorted(maps.Keys(profiles))
	for _, name := range names {
		requests, err := profiles.Select(base, name)
		if err == nil {
			err = ValidateBundle(dir, requests)
		}
		if err != nil {
			return nil, fmt.Errorf("profile %q: %w", name, err)
		}
	}
	return names, nil
}
