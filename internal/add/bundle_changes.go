package add

import (
	"errors"

	"go.yaml.in/yaml/v3"

	"rdt/internal/preset"
)

type managedChanges struct {
	compose []byte
	files   []preset.File
}

func prepareManagedChanges(project composeProject, plan compiledBundlePlan) (managedChanges, error) {
	changes := managedChanges{compose: project.target.data}
	additions := &yaml.Node{Kind: yaml.MappingNode}
	sections := make(map[string]*yaml.Node)
	newFiles := make(map[string]bool)
	updated := false
	for _, resource := range plan.resources {
		switch resource.status {
		case BundleUpdate:
			if resource.kind != "service" {
				return managedChanges{}, errors.New("unsupported managed resource update")
			}
			merged, err := updateManagedService(changes.compose, resource.name, resource.node)
			if err != nil {
				return managedChanges{}, errors.New("cannot update the managed image without changing other Compose content")
			}
			changes.compose = merged
			updated = true
		case BundleCreate:
			if resource.kind == "file" {
				newFiles[resource.name] = true
				continue
			}
			sectionName := resource.kind + "s"
			section := sections[sectionName]
			if section == nil {
				section = &yaml.Node{Kind: yaml.MappingNode}
				sections[sectionName] = section
				additions.Content = append(additions.Content, yamlString(sectionName), section)
			}
			section.Content = append(section.Content, yamlString(resource.name), resource.node)
		}
	}

	if len(additions.Content) != 0 {
		fragment, err := yaml.Marshal(additions)
		if err != nil {
			return managedChanges{}, errors.New("cannot encode the managed Compose additions")
		}
		merged, _, err := mergeComposeMapping(changes.compose, fragment, additions, project.base, "")
		if err != nil {
			return managedChanges{}, errors.New("cannot merge the managed additions into the Compose file")
		}
		changes.compose = merged
	}
	if updated || len(additions.Content) != 0 || len(newFiles) != 0 {
		if err := project.checkBundleReferences(changes.compose); err != nil {
			return managedChanges{}, errors.New("cannot verify the resulting Compose references")
		}
	}
	if services := sections["services"]; services != nil {
		if err := project.checkBatchPorts(changes.compose, services); err != nil {
			return managedChanges{}, errors.New("cannot verify published ports for the new services")
		}
	}
	for _, file := range plan.files {
		if !newFiles[file.Path] {
			continue
		}
		if _, safe := companionName(file.Path); !safe {
			return managedChanges{}, errors.New("cannot safely track the generated companion file")
		}
		changes.files = append(changes.files, file)
	}
	if err := checkArtifacts(project.root, project.target.name, changes.files); err != nil {
		return managedChanges{}, errors.New("cannot safely create the managed project files")
	}
	if len(newFiles) != len(changes.files) {
		return managedChanges{}, errors.New("cannot find the rendered companion files for the managed bundle")
	}
	return changes, nil
}
