package add

import (
	"bytes"
	"errors"
	"slices"
	"strings"

	"github.com/distribution/reference"
	"go.yaml.in/yaml/v3"
)

func managedServiceUpdate(current, desired *yaml.Node) bool {
	if current == nil || desired == nil || current.Kind != yaml.MappingNode || desired.Kind != yaml.MappingNode ||
		!plainBundleSource(current) || !plainBundleSource(desired) {
		return false
	}
	old, err := lookup(current, "image")
	if err != nil || !managedLiteralImage(old) {
		return false
	}
	next, err := lookup(desired, "image")
	if err != nil || !managedLiteralImage(next) || old.Value == next.Value || len(current.Content) != len(desired.Content) {
		return false
	}
	for i := 0; i < len(current.Content); i += 2 {
		key := current.Content[i]
		if key.Value == "image" {
			continue
		}
		value, err := lookup(desired, key.Value)
		if err != nil || value == nil {
			return false
		}
		oldValue, oldErr := canonicalBundleValue(current.Content[i+1])
		newValue, newErr := canonicalBundleValue(value)
		if oldErr != nil || newErr != nil || !bytes.Equal(oldValue, newValue) {
			return false
		}
	}
	return true
}

func managedLiteralImage(node *yaml.Node) bool {
	if node == nil || node.Kind != yaml.ScalarNode || node.Tag != "!!str" || node.Anchor != "" ||
		node.Style&^(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 || strings.ContainsAny(node.Value, "$\r\n") {
		return false
	}
	_, err := reference.ParseNormalizedNamed(node.Value)
	return err == nil
}

func patchManagedService(original []byte, root, services, current, desired *yaml.Node) ([]byte, error) {
	if root == nil || services == nil || current == nil || !slices.Contains(root.Content, services) ||
		!slices.Contains(services.Content, current) || services.Kind != yaml.MappingNode || services.Tag != "!!map" ||
		!managedServiceUpdate(current, desired) || referencesAnchor(root, services) || referencesAnchor(root, root) {
		return nil, errors.New("cannot update the managed service with this YAML layout")
	}
	old, _ := lookup(current, "image")
	next, _ := lookup(desired, "image")
	value := yamlString(next.Value)
	value.Style = old.Style
	merged, _, err := replaceServiceFields(original, root, services, current, yamlMapping("image", value))
	return merged, err
}

func updateManagedService(original []byte, name string, desired *yaml.Node) ([]byte, error) {
	root, err := parseMapping(bytes.TrimPrefix(original, bom))
	if err != nil {
		return nil, err
	}
	services, current, err := locateService(root, name)
	if err != nil {
		return nil, err
	}
	return patchManagedService(original, root, services, current, desired)
}
