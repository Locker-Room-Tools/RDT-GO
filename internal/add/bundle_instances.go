package add

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"rdt/internal/preset"
)

type instanceBinding struct {
	overrides  map[string]any
	dependency string
	stateless  bool
}

// withInstanceCatalog keeps local definitions scoped to one bundle operation.
// Drafts and legacy requests can be reused without mutating caller data.
func withInstanceCatalog(requests []PresetRequest, dir string) ([]PresetRequest, error) {
	if len(requests) == 0 || requests[0].Name == "" {
		return requests, nil
	}
	catalog := requests[0].instances
	var err error
	if catalog == nil {
		catalog, err = preset.Instances(dir)
		if err != nil {
			return nil, err
		}
	} else {
		root := ""
		if dir != "" {
			root, err = canonicalBundlePath(dir)
		}
		if err != nil || root != catalog.Directory() {
			return nil, errors.New("named preset catalog changed")
		}
	}
	named := slices.Clone(requests)
	for i, request := range named {
		if request.CatalogDir != "" || request.SourceURL != "" || !preset.ValidID(request.ID) || request.instances != requests[0].instances {
			return nil, errors.New("named instances require unqualified preset IDs from one catalog")
		}
		named[i].instances = catalog
	}
	return named, nil
}

func resolveInstanceBindings(requests []PresetRequest, dir string) ([]PresetRequest, map[string]instanceBinding, error) {
	if !slices.ContainsFunc(requests, func(request PresetRequest) bool {
		return request.Name != "" || len(request.References) != 0
	}) {
		return requests, nil, nil
	}
	requests, err := withInstanceCatalog(requests, dir)
	if err != nil {
		return nil, nil, err
	}
	byName := make(map[string]PresetRequest, len(requests))
	for i, request := range requests {
		if !preset.ValidInstanceName(request.Name) {
			return nil, nil, fmt.Errorf("bundle preset %d needs a valid instance name", i+1)
		}
		if _, duplicate := byName[request.Name]; duplicate {
			return nil, nil, fmt.Errorf("bundle repeats instance name %q", request.Name)
		}
		byName[request.Name] = request
	}
	bindings := make(map[string]instanceBinding, len(requests))
	for _, request := range requests {
		binding, err := bindInstance(request, byName)
		if err != nil {
			return nil, nil, fmt.Errorf("bundle instance %q: %w", request.Name, err)
		}
		bindings[request.Name] = binding
	}
	return requests, bindings, nil
}

func bindInstance(request PresetRequest, byName map[string]PresetRequest) (instanceBinding, error) {
	info := request.instances.Lookup(request.ID)
	if info.Storage == "" {
		return instanceBinding{}, fmt.Errorf("preset %q does not support named instances in the selected catalog", request.ID)
	}
	binding := instanceBinding{overrides: request.Overrides, stateless: info.Storage == "none"}
	ref := info.Reference
	key := ref.Parameter
	if key == "" {
		if len(request.References) > 0 {
			return binding, errors.New("unsupported instance reference parameter")
		}
		return binding, nil
	}
	if _, supplied := request.Overrides[ref.PortParameter]; ref.PortParameter != "" && supplied {
		return binding, fmt.Errorf("named %s uses the internal port of its database instead of params.%s", request.ID, ref.PortParameter)
	}
	if _, supplied := request.Overrides[key]; supplied {
		return binding, referenceError(ref, byName, "use references.%s to select a named %s instance")
	}
	target, linked := request.References[key]
	if len(request.References) != 0 && (!linked || len(request.References) != 1) {
		return binding, referenceError(ref, byName, "unsupported instance reference parameter, use references.%s for a %s instance")
	}
	if !linked {
		if ref.Required {
			return binding, referenceError(ref, byName, "references.%s must select a named %s instance")
		}
		return binding, nil
	}
	source := byName[target]
	if !slices.Contains(ref.Providers, source.ID) {
		return binding, referenceError(ref, byName, "references.%s must name a %s instance in the bundle")
	}
	provider := request.instances.Lookup(source.ID)
	port, err := provider.ServicePort(source.Overrides)
	if err != nil {
		return binding, err
	}
	binding.overrides = make(map[string]any, len(request.Overrides)+2)
	maps.Copy(binding.overrides, request.Overrides)
	binding.overrides[key] = ref.Address(target, strconv.FormatInt(port, 10))
	if ref.PortParameter != "" {
		binding.overrides[ref.PortParameter] = port
	}
	binding.dependency = target
	return binding, nil
}

func referenceError(ref preset.InstanceReference, byName map[string]PresetRequest, format string) error {
	message := fmt.Sprintf(format, ref.Parameter, strings.Join(ref.Providers, " or "))
	var candidates []string
	for name, request := range byName {
		if slices.Contains(ref.Providers, request.ID) {
			candidates = append(candidates, name)
		}
	}
	if len(candidates) > 0 {
		slices.Sort(candidates)
		message += ". Compatible instances: " + strings.Join(candidates, ", ")
	}
	return errors.New(message)
}
