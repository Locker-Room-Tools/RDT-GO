package add

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	"go.yaml.in/yaml/v3"
)

type instanceResources struct {
	environmentOwners map[string]string
	environmentUses   map[string]map[string]bool
	volumeKeys        []string
}

func (r *instanceResources) record(request PresetRequest, binding instanceBinding, fragment *yaml.Node) error {
	name := request.Name
	services, err := lookup(fragment, "services")
	if err != nil || services == nil {
		return errors.New("named preset requires a service section")
	}
	service, err := lookup(services, name)
	if err != nil || service == nil {
		return errors.New("named preset did not render the requested service name")
	}
	local := request.instances.Directory() != ""
	if local {
		if err := checkLocalInstance(request, fragment, service); err != nil {
			return err
		}
	}
	if dependency := binding.dependency; dependency != "" {
		if err := setStartupDependencies(service, []StartupDependency{{dependency, types.ServiceConditionHealthy}}); err != nil {
			return err
		}
	}

	volumes, err := lookup(fragment, "volumes")
	if binding.stateless {
		// Stateless clients must not claim storage.
		mounts, mountErr := lookup(service, "volumes")
		if err != nil || volumes != nil || mountErr != nil || mounts != nil {
			return fmt.Errorf("named %s must not declare storage", request.ID)
		}
	} else {
		volume := name + "-data"
		if err != nil || volumes == nil || len(volumes.Content) != 2 || volumes.Content[0].Value != volume ||
			volumes.Content[1].Kind != yaml.MappingNode || len(volumes.Content[1].Content) != 0 {
			return errors.New("named preset requires a single instance-scoped data volume")
		}
		r.volumeKeys = append(r.volumeKeys, volume)
	}

	environment, err := lookup(service, "environment")
	if err != nil {
		return err
	}
	if r.environmentOwners == nil {
		r.environmentOwners = make(map[string]string)
		r.environmentUses = make(map[string]map[string]bool)
	}
	if environment != nil {
		owned, err := instanceEnvironment(environment)
		if err != nil {
			return err
		}
		for _, key := range slices.Sorted(maps.Keys(owned)) {
			if owner := r.environmentOwners[key]; owner != "" {
				return fmt.Errorf("environment variable %q is shared by instances %q and %q", key, owner, name)
			}
			r.environmentOwners[key] = name
		}
	}
	uses, err := instanceEnvironment(fragment)
	if err != nil {
		return err
	}
	if local {
		prefix := "RDT_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_")) + "_"
		for key := range uses {
			if !strings.HasPrefix(key, prefix) {
				return errors.New("local named services require instance-scoped environment variables")
			}
			if owner := r.environmentOwners[key]; owner != "" && owner != name {
				return errors.New("environment variable is shared by local instances")
			}
			r.environmentOwners[key] = name
		}
	}
	r.environmentUses[name] = uses
	return nil
}

func instanceEnvironment(node *yaml.Node) (map[string]bool, error) {
	variables := make(map[string]bool)
	if err := collectEnvironment(node, variables, make(map[*yaml.Node]bool)); err != nil {
		return nil, errors.New("invalid environment interpolation in named bundle Compose")
	}
	// Treat names consistently across hosts with case-sensitive and case-insensitive environments.
	folded := make(map[string]bool, len(variables))
	for key := range variables {
		folded[strings.ToUpper(key)] = true
	}
	return folded, nil
}

func (r *instanceResources) checkEnvironmentIsolation() error {
	instanceNames := slices.Sorted(maps.Keys(r.environmentUses))
	for _, key := range slices.Sorted(maps.Keys(r.environmentOwners)) {
		for _, name := range instanceNames {
			if r.environmentUses[name][key] && r.environmentOwners[key] != name {
				return fmt.Errorf("environment variable %q for instance %q is also used by instance %q", key, r.environmentOwners[key], name)
			}
		}
	}
	return nil
}

func (r *instanceResources) checkProject(project composeProject) error {
	if err := r.checkEnvironmentIsolation(); err != nil {
		return err
	}
	for _, snapshot := range []*composeSnapshot{project.base, &project.target} {
		if snapshot == nil || len(snapshot.data) == 0 {
			continue
		}
		root, err := parseMapping(snapshot.data)
		if err != nil {
			return err
		}
		if err := r.checkExistingProjectResources(root); err != nil {
			return err
		}
	}
	return nil
}

func (r *instanceResources) checkExistingProjectResources(root *yaml.Node) error {
	if root == nil {
		return nil
	}
	if err := r.checkExistingVolumes(root); err != nil {
		return err
	}
	return r.checkExistingServices(root)
}

func (r *instanceResources) checkExistingServices(root *yaml.Node) error {
	used := make(map[string]bool)
	if len(r.environmentOwners) != 0 {
		var err error
		used, err = instanceEnvironment(root)
		if err != nil {
			return err
		}
	}
	services, err := lookup(root, "services")
	if err != nil {
		return err
	}
	if services != nil {
		var definitions map[string]map[string]any
		if err := services.Decode(&definitions); err != nil {
			return errors.New("cannot inspect existing Compose services")
		}
		for _, name := range slices.Sorted(maps.Keys(definitions)) {
			service := definitions[name]
			for _, alias := range defaultNetworkAliases(name, service) {
				if strings.Contains(alias, "$") {
					return fmt.Errorf("cannot check named instance hostnames against an interpolated alias of Compose service %q", name)
				}
				if instance := strings.ToLower(alias); r.environmentUses[instance] != nil {
					return fmt.Errorf("instance name %q is already an alias of Compose service %q on the default network", instance, name)
				}
			}
			switch environment := service["environment"].(type) {
			case map[string]any:
				for key, value := range environment {
					if value == nil {
						used[strings.ToUpper(key)] = true
					}
				}
			case []any:
				for _, entry := range environment {
					if key, ok := entry.(string); ok && !strings.Contains(key, "=") {
						used[strings.ToUpper(key)] = true
					}
				}
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(r.environmentOwners)) {
		if used[key] {
			return fmt.Errorf("environment variable %q for instance %q is already used by the selected Compose files", key, r.environmentOwners[key])
		}
	}
	return nil
}

func defaultNetworkAliases(name string, service map[string]any) []string {
	if mode, _ := service["network_mode"].(string); mode != "" {
		return nil
	}
	names := []string{name}
	switch networks := service["networks"].(type) {
	case map[string]any:
		attachment, connected := networks["default"]
		if len(networks) != 0 && !connected {
			return nil
		}
		settings, _ := attachment.(map[string]any)
		aliases, _ := settings["aliases"].([]any)
		for _, alias := range aliases {
			if value, ok := alias.(string); ok {
				names = append(names, value)
			}
		}
	case []any:
		if len(networks) != 0 && !slices.Contains(networks, "default") {
			return nil
		}
	}
	if container, _ := service["container_name"].(string); container != "" {
		names = append(names, container)
	}
	return names
}

func (r *instanceResources) checkExistingVolumes(root *yaml.Node) error {
	section, err := lookup(root, "volumes")
	if err != nil || section == nil {
		return err
	}
	var volumes map[string]map[string]any
	if err := section.Decode(&volumes); err != nil {
		return errors.New("cannot inspect existing Compose volume names")
	}
	for _, key := range slices.Sorted(maps.Keys(volumes)) {
		config := volumes[key]
		engineName, _ := config["name"].(string)
		if engineName == "" {
			switch external := config["external"].(type) {
			case bool:
				if external {
					engineName = key
				}
			case map[string]any:
				engineName, _ = external["name"].(string)
			}
		}
		if strings.Contains(engineName, "$") {
			return fmt.Errorf("cannot check named volume isolation against interpolated Compose volume %q", key)
		}
		for _, volume := range r.volumeKeys {
			// The Compose project name can be selected at launch time. Guard the
			// suffix, which is invariant for an implicitly named volume.
			if strings.HasSuffix(engineName, "_"+volume) {
				return fmt.Errorf("named volume %q may share storage with existing Compose volume %q", volume, key)
			}
		}
	}
	return nil
}
