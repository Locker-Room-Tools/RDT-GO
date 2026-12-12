package preset

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// PublicParameters converts supplied overrides to typed data for export.
// It refuses to serialize parameters marked secret by the preset manifest.
func (p *Loaded) PublicParameters(overrides map[string]any) (map[string]any, error) {
	values := make(map[string]any, len(overrides))
	for _, name := range slices.Sorted(maps.Keys(overrides)) {
		param, ok := p.config.Parameters[name]
		if !ok || !templateKey.MatchString(name) {
			return nil, errors.New("unknown parameter in supplied object")
		}
		if param.Secret {
			return nil, fmt.Errorf("secret parameter %q cannot be saved in a bundle", name)
		}
		value, err := param.value(overrides[name], true)
		if err != nil {
			return nil, fmt.Errorf("parameter %q %w", name, err)
		}
		values[name] = value
	}
	return values, nil
}
