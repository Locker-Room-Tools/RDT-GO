package add

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"rdt/internal/preset"
)

// ExportBundle recovers only settings that reproduce the entire supplied model.
// Cleanup records track file ownership, not preset identity. Never trust a label
// or a service name as evidence that the rest of the service is unmodified.
func ExportBundle(path string) ([]PresetRequest, error) {
	project, err := (ComposeFiles{Output: path}).open()
	if err != nil {
		return nil, errors.New("expected a readable regular Compose file")
	}
	defer project.root.Close()
	root, err := parseMapping(bytes.TrimPrefix(project.target.data, bom))
	if err != nil || root == nil || !plainBundleSource(root) {
		return nil, errors.New("expected one plain Compose mapping without aliases, merge keys or custom tags")
	}
	services, err := lookup(root, "services")
	if err != nil || services == nil || services.Kind != yaml.MappingNode || len(services.Content) == 0 {
		return nil, errors.New("bundle export requires a nonempty services mapping")
	}

	// Only expose presets with a single service, one optional publication
	// and no generated companion files. Match the catalog's own default image.
	images := make(map[string]string)
	for _, id := range []string{"postgres", "pgadmin", "redis", "valkey", "mysql", "mariadb", "phpmyadmin", "mongodb", "mongo-express",
		"kafka", "kafka-ui", "seq", "zookeeper", "elasticsearch", "kibana"} {
		image := preset.DescribeMetadata(id, "").Image
		if _, exists := images[image]; exists {
			images[image] = ""
		} else {
			images[image] = id
		}
	}
	var requests []PresetRequest
	err = eachEntry(services, func(name, service *yaml.Node) error {
		request, err := exportService(name.Value, service, images)
		if err != nil {
			return fmt.Errorf("service %d: %w", len(requests)+1, err)
		}
		requests = append(requests, request)
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Try v1 and v2 separately. A service called postgres can be a named
	// instance too, and the two use different environment variable names.
	var original map[string]any
	if err := root.Decode(&original); err != nil {
		return nil, errors.New("cannot decode Compose mapping")
	}
	named := matchesBundle(requests, original)
	legacy := make([]PresetRequest, len(requests))
	for i, request := range requests {
		if request.Name != request.ID || len(request.References) > 0 {
			legacy = nil
			break
		}
		request.Name = ""
		legacy[i] = request
	}
	if legacy != nil && !matchesBundle(legacy, original) {
		legacy = recoverKafkaUI(legacy, original)
	}
	if legacy != nil {
		if named {
			return nil, errors.New("ambiguous preset instance identity")
		}
		return legacy, nil
	}
	if named {
		return requests, nil
	}
	return nil, errors.New("no built-in bundle reproduces the complete Compose file. Check custom settings, service endpoints and extra resources. No partial bundle was exported")
}

// Version 1 has no references. Derive a second candidate only from the
// local broker's numeric listener, never from arbitrary client credentials.
func recoverKafkaUI(legacy []PresetRequest, original map[string]any) []PresetRequest {
	var port int64
	var ui *PresetRequest
	for i, request := range legacy {
		switch request.ID {
		case "kafka":
			port, _ = request.Overrides["internal_port"].(int64)
		case "kafka-ui":
			ui = &legacy[i]
		}
	}
	if ui == nil || port == 0 {
		return nil
	}
	ui.Overrides = maps.Clone(ui.Overrides)
	ui.Overrides["bootstrap_servers"] = fmt.Sprintf("kafka:%d", port)
	if !matchesBundle(legacy, original) {
		return nil
	}
	return legacy
}

func matchesBundle(requests []PresetRequest, original map[string]any) bool {
	plan, err := (composeProject{}).planBatch("", requests, Options{}, true)
	if err != nil || plan.secret || len(plan.files) != 0 {
		return false
	}
	var candidate map[string]any
	return yaml.Unmarshal(plan.merged, &candidate) == nil && reflect.DeepEqual(original, candidate)
}

func plainBundleSource(n *yaml.Node) bool {
	if n.Anchor != "" || n.Kind == yaml.AliasNode || n.Style&yaml.TaggedStyle != 0 || n.Tag == "!!merge" {
		return false
	}
	for _, child := range n.Content {
		if !plainBundleSource(child) {
			return false
		}
	}
	return true
}

func exportService(name string, service *yaml.Node, images map[string]string) (PresetRequest, error) {
	var fields struct {
		Image       string         `yaml:"image"`
		Ports       []string       `yaml:"ports"`
		Depends     map[string]any `yaml:"depends_on"`
		Environment map[string]any `yaml:"environment"`
	}
	if service.Kind != yaml.MappingNode || service.Decode(&fields) != nil {
		return PresetRequest{}, errors.New("expected a service mapping with short port syntax and mapping dependencies")
	}
	id, known := images[fields.Image]
	if !known {
		return PresetRequest{}, errors.New("image is outside the export catalog or uses a custom tag. Keep the original bundle for presets with generated files")
	}
	if id == "" {
		return PresetRequest{}, errors.New("image matches multiple preset candidates")
	}
	params := map[string]any{"publish": len(fields.Ports) > 0}
	request := PresetRequest{ID: id, Name: name, Overrides: params}
	if len(fields.Ports) > 0 {
		parts := strings.Split(fields.Ports[0], ":")
		if len(fields.Ports) != 1 || len(parts) != 3 || parts[0] != "127.0.0.1" {
			return PresetRequest{}, errors.New("expected one loopback port binding")
		}
		port, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || port < 1 || port > 65535 {
			return PresetRequest{}, errors.New("expected a numeric host port")
		}
		params["port"] = port
	}
	if id == "kafka" {
		listeners, _ := fields.Environment["KAFKA_LISTENERS"].(string)
		internal, _, _ := strings.Cut(listeners, ",")
		port, err := strconv.ParseInt(strings.TrimPrefix(internal, "INTERNAL://:"), 10, 64)
		if err != nil || port < 1 || port > 65535 {
			return PresetRequest{}, errors.New("expected a numeric internal Kafka listener")
		}
		params["internal_port"] = port
	}
	if len(fields.Depends) > 0 {
		catalog, err := preset.Instances("")
		if err != nil {
			return PresetRequest{}, err
		}
		parameter := catalog.Lookup(id).Reference.Parameter
		if parameter == "" || len(fields.Depends) != 1 {
			return PresetRequest{}, errors.New("unsupported or ambiguous service dependency")
		}
		for target := range fields.Depends {
			request.References = map[string]string{parameter: target}
		}
	}
	return request, nil
}
