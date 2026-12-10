package add

import (
	"regexp"
	"slices"

	"go.yaml.in/yaml/v3"
)

var containerNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]+$`)

func setContainerName(fragment []byte, name string) ([]byte, error) {
	root, err := validateFragment(fragment)
	if err != nil {
		return nil, err
	}
	services, err := lookup(root, "services")
	if err != nil {
		return nil, err
	}
	service := services.Content[1]
	if service.Kind == yaml.AliasNode {
		copy := *service.Alias
		copy.Anchor = ""
		copy.Content = slices.Clone(copy.Content)
		service = &copy
		services.Content[1] = service
	}
	for i := 0; i < len(service.Content); i += 2 {
		if service.Content[i].Value == "container_name" {
			service.Content[i+1] = yamlString(name)
			return yaml.Marshal(root)
		}
	}
	service.Content = append(service.Content, yamlString("container_name"), yamlString(name))
	return yaml.Marshal(root)
}
