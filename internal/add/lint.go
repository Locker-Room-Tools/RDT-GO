package add

import (
	"cmp"
	"errors"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/compose-spec/compose-go/v2/format"
	"github.com/compose-spec/compose-go/v2/types"
	"go.yaml.in/yaml/v3"

	"rdt/internal/diagnostics"
)

type LintLocation struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

type LintFinding struct {
	Severity string        `json:"severity"`
	Code     string        `json:"code"`
	Message  string        `json:"message"`
	Location LintLocation  `json:"location"`
	Related  *LintLocation `json:"related,omitempty"`
}

type composeLinter struct {
	file     string
	findings []LintFinding
	ports    map[diagnostics.PublishedEndpoint][]lintPort
}

var composeLintYAMLLine = regexp.MustCompile(`^yaml: line ([0-9]+):|^duplicate YAML key .* at line ([0-9]+)$`)

// LintCompose examines local Compose source without resolving environment or runtime state.
func LintCompose(files []string) ([]LintFinding, error) {
	return lintCompose(files, os.Stat, os.ReadFile)
}

// LintComposeIn restricts source reads to a project, including symlink resolution.
func LintComposeIn(root *os.Root, files []string) ([]LintFinding, error) {
	return lintCompose(files, root.Stat, root.ReadFile)
}

func lintCompose(files []string, stat func(string) (os.FileInfo, error), readFile func(string) ([]byte, error)) ([]LintFinding, error) {
	findings := []LintFinding{}
	if len(files) == 0 {
		return findings, &Failure{Kind: InputFailure, Err: errors.New("compose lint requires an explicit -f path")}
	}
	for i, file := range files {
		lint := composeLinter{file: file, ports: make(map[diagnostics.PublishedEndpoint][]lintPort)}
		if info, err := stat(file); err != nil || !info.Mode().IsRegular() {
			lint.add(nil, "error", "read_error", "Expected a readable regular Compose file.")
		} else if data, err := readFile(file); err != nil {
			lint.add(nil, "error", "read_error", "Could not read the Compose file.")
		} else {
			lint.checkDocument(data, len(files) > 1, i == 0)
		}
		slices.SortStableFunc(lint.findings, func(a, b LintFinding) int {
			return cmp.Or(cmp.Compare(a.Location.Line, b.Location.Line), cmp.Compare(a.Location.Column, b.Location.Column))
		})
		findings = append(findings, lint.findings...)
	}
	if slices.ContainsFunc(findings, func(f LintFinding) bool { return f.Severity == "error" }) {
		return findings, &Failure{Kind: ProjectFailure, Err: errors.New("compose lint found errors")}
	}
	return findings, nil
}

func (lint *composeLinter) checkDocument(data []byte, multipleFiles, firstFile bool) {
	root, err := parseMapping(data)
	var anchor *duplicateYAMLAnchor
	if errors.As(err, &anchor) {
		lint.skip(anchor.node, "Compose checks were skipped because a YAML anchor name is reused.")
		return
	}
	if err != nil || root == nil {
		location := &yaml.Node{Line: 1, Column: 1}
		if err != nil {
			match := composeLintYAMLLine.FindStringSubmatch(err.Error())
			if len(match) > 0 {
				if line, err := strconv.Atoi(match[1] + match[2]); err == nil && line > 0 {
					location.Line = line
				}
			}
		}
		lint.add(location, "error", "invalid_yaml", "Expected one valid Compose YAML mapping.")
		return
	}
	if multipleFiles {
		if firstFile {
			lint.skip(root, "Compose checks were skipped because multiple files require Compose override merging.")
		}
		return
	}
	if override := lintOverrideTag(root); override != nil {
		lint.skip(override, "Compose checks were skipped because override tags require Compose merging.")
		return
	}
	fields := lint.mapping(root, "The project mapping cannot be read statically.")
	if fields == nil {
		return
	}
	if include := fields["include"]; include != nil {
		lint.skip(include, "Compose checks were skipped because included projects require Compose loading.")
		return
	}
	lint.checkServices(fields, root)
}

func (lint *composeLinter) add(node *yaml.Node, severity, code, message string) {
	lint.findings = append(lint.findings, LintFinding{
		Severity: severity, Code: code, Message: message, Location: lint.location(node),
	})
}

func (lint *composeLinter) location(node *yaml.Node) LintLocation {
	if node == nil {
		return LintLocation{File: lint.file, Line: 1, Column: 1}
	}
	return LintLocation{File: lint.file, Line: node.Line, Column: node.Column}
}

func (lint *composeLinter) skip(node *yaml.Node, reason string) {
	lint.add(node, "warning", "unsupported", reason)
}

func lintOverrideTag(node *yaml.Node) *yaml.Node {
	if node.Tag == "!reset" || node.Tag == "!override" {
		return node
	}
	for _, child := range node.Content {
		if tag := lintOverrideTag(child); tag != nil {
			return tag
		}
	}
	return nil
}

func (lint *composeLinter) mapping(node *yaml.Node, reason string) map[string]*yaml.Node {
	fields := map[string]*yaml.Node{}
	if node == nil {
		return fields
	}
	if err := eachEntry(node, func(key, value *yaml.Node) error {
		if !lintString(key) {
			return errors.New("expected a literal key")
		}
		fields[key.Value] = value
		return nil
	}); err != nil {
		lint.skip(node, reason)
		return nil
	}
	return fields
}

func lintString(node *yaml.Node) bool {
	return node != nil && node.Kind == yaml.ScalarNode && node.Tag == "!!str" && !strings.Contains(node.Value, "$")
}

func lintHasProfiles(node *yaml.Node) bool {
	return node != nil && (node.Kind != yaml.SequenceNode || len(node.Content) > 0)
}

func (lint *composeLinter) checkServices(fields map[string]*yaml.Node, root *yaml.Node) {
	services := fields["services"]
	if services == nil {
		lint.skip(root, "There is no services section to check.")
		return
	}
	if jobs := fields["jobs"]; jobs != nil {
		lint.skip(jobs, "Compose jobs are outside the static service checks.")
	}
	known := lint.mapping(services, "Service declarations cannot be read statically.")
	if known == nil {
		return
	}
	networks := lint.mapping(fields["networks"], "Network declarations cannot be read statically.")
	if networks != nil {
		networks["default"] = nil
	}
	volumes := lint.mapping(fields["volumes"], "Volume declarations cannot be read statically.")
	dependencies := make(map[string][]*yaml.Node, len(known))
	profiled := map[string]bool{}
	healthRequired := map[string]bool{}
	var withoutProbe []*yaml.Node

	for service := range slices.Chunk(services.Content, 2) {
		name, node := service[0], service[1]
		serviceFields := lint.mapping(node, "Service fields cannot be read statically.")
		if serviceFields == nil {
			continue
		}
		if extends := serviceFields["extends"]; extends != nil {
			lint.skip(extends, "Service checks were skipped because extends requires Compose inheritance.")
			continue
		}
		if provider := serviceFields["provider"]; provider != nil {
			lint.skip(provider, "Service checks were skipped because a provider supplies the service.")
			continue
		}
		dependencies[name.Value] = lint.checkDependencies(serviceFields["depends_on"], known, healthRequired)
		profiled[name.Value] = lintHasProfiles(serviceFields["profiles"])
		lint.checkImplicitDependencies(serviceFields)
		lint.checkNetworks(serviceFields["networks"], networks)
		lint.checkVolumes(serviceFields["volumes"], volumes)
		lint.checkPorts(serviceFields, name.Value)
		lint.checkAdvisories(serviceFields)
		if serviceFields["healthcheck"] == nil {
			withoutProbe = append(withoutProbe, name)
		}
	}
	// A dependent may appear after its target in the document.
	for _, name := range withoutProbe {
		if healthRequired[name.Value] {
			lint.add(name, "warning", "missing_healthcheck", "A dependency waits for service_healthy. Verify the image supplies a healthcheck or declare one in Compose.")
		} else {
			lint.add(name, "note", "missing_healthcheck", "No Compose healthcheck declared. The image may supply one.")
		}
	}
	lint.checkCycles(services, dependencies, profiled)
}

func (lint *composeLinter) checkImplicitDependencies(fields map[string]*yaml.Node) {
	for _, key := range []string{"links", "volumes_from"} {
		if node := fields[key]; node != nil && (node.Kind != yaml.SequenceNode || len(node.Content) > 0) {
			lint.skip(node, "Implicit dependencies from links or volumes_from were skipped.")
		}
	}
	for _, key := range []string{"network_mode", "ipc", "pid"} {
		if node := fields[key]; node != nil && (!lintString(node) || strings.HasPrefix(node.Value, "service:")) {
			lint.skip(node, "Implicit dependencies from service namespace references were skipped.")
		}
	}
}

func (lint *composeLinter) checkDependencies(node *yaml.Node, known map[string]*yaml.Node, healthRequired map[string]bool) []*yaml.Node {
	if node == nil {
		return nil
	}
	var edges []*yaml.Node
	add := func(name *yaml.Node) {
		if !lintString(name) || name.Value == "" {
			lint.skip(name, "A depends_on service reference cannot be read statically.")
		} else if _, exists := known[name.Value]; exists {
			edges = append(edges, name)
		} else {
			lint.add(name, "error", "missing_dependency", "A depends_on service is not declared.")
		}
	}
	switch node.Kind {
	case yaml.SequenceNode:
		for _, name := range node.Content {
			add(name)
		}
	case yaml.MappingNode:
		for entry := range slices.Chunk(node.Content, 2) {
			options := lint.mapping(entry[1], "A depends_on entry cannot be read statically.")
			if options == nil {
				continue
			}
			if value := options["required"]; value != nil && value.Tag != "!!bool" {
				lint.skip(value, "A depends_on required value cannot be read statically.")
				continue
			}
			if condition := options["condition"]; lintString(entry[0]) && lintString(condition) && condition.Value == "service_healthy" {
				healthRequired[entry[0].Value] = true
			}
			add(entry[0])
		}
	default:
		lint.skip(node, "The depends_on field cannot be read statically.")
	}
	return edges
}

func (lint *composeLinter) checkCycles(services *yaml.Node, dependencies map[string][]*yaml.Node, profiled map[string]bool) {
	visited := map[string]bool{}
	active := map[string]bool{}
	var visit func(string)
	visit = func(service string) {
		if visited[service] {
			return
		}
		visited[service], active[service] = true, true
		for _, edge := range dependencies[service] {
			if profiled[service] || profiled[edge.Value] {
				lint.skip(edge, "Dependency cycle checks were skipped for an edge involving a service with profiles.")
			} else if active[edge.Value] {
				lint.add(edge, "error", "dependency_cycle", "This depends_on entry closes a dependency cycle.")
			} else {
				visit(edge.Value)
			}
		}
		delete(active, service)
	}
	for entry := range slices.Chunk(services.Content, 2) {
		visit(entry[0].Value)
	}
}

func (lint *composeLinter) checkNetworks(node *yaml.Node, declared map[string]*yaml.Node) {
	if node == nil || declared == nil {
		return
	}
	check := func(name *yaml.Node) {
		if !lintString(name) || name.Value == "" {
			lint.skip(name, "A network reference cannot be read statically.")
		} else if _, exists := declared[name.Value]; !exists {
			lint.add(name, "error", "undeclared_network", "A referenced network is not declared.")
		}
	}
	switch node.Kind {
	case yaml.SequenceNode:
		for _, name := range node.Content {
			check(name)
		}
	case yaml.MappingNode:
		for entry := range slices.Chunk(node.Content, 2) {
			check(entry[0])
		}
	default:
		lint.skip(node, "The networks field cannot be read statically.")
	}
}

func (lint *composeLinter) checkVolumes(node *yaml.Node, declared map[string]*yaml.Node) {
	if node == nil || declared == nil {
		return
	}
	if node.Kind != yaml.SequenceNode {
		lint.skip(node, "The volumes field cannot be read statically.")
		return
	}
	for _, mount := range node.Content {
		source, location := "", mount
		switch {
		case lintString(mount):
			volume, err := format.ParseVolume(mount.Value)
			if err != nil {
				lint.skip(mount, "A volume mount cannot be read statically.")
				continue
			}
			if volume.Type == types.VolumeTypeVolume {
				source = volume.Source
			}
		case mount.Kind == yaml.MappingNode:
			fields := lint.mapping(mount, "A volume mount cannot be read statically.")
			if fields == nil {
				continue
			}
			if kind := fields["type"]; !lintString(kind) {
				lint.skip(mount, "A volume type cannot be read statically.")
				continue
			} else if kind.Value != types.VolumeTypeVolume {
				continue
			}
			if value := fields["source"]; value != nil {
				if !lintString(value) {
					lint.skip(value, "A volume source cannot be read statically.")
					continue
				}
				source, location = value.Value, value
			}
		default:
			lint.skip(mount, "A volume mount cannot be read statically.")
			continue
		}
		if _, exists := declared[source]; source != "" && !exists {
			lint.add(location, "error", "undeclared_volume", "A referenced named volume is not declared.")
		}
	}
}

func (lint *composeLinter) checkAdvisories(fields map[string]*yaml.Node) {
	if image := fields["image"]; image != nil {
		if !lintString(image) {
			lint.skip(image, "The image reference cannot be read statically.")
		} else if image.Value != "" && !strings.Contains(image.Value, "@") {
			name := image.Value[strings.LastIndex(image.Value, "/")+1:]
			_, tag, tagged := strings.Cut(name, ":")
			if !tagged || tag == "latest" {
				lint.add(image, "warning", "latest_image", "Service uses an explicit or implicit latest image tag.")
			}
		}
	}
	healthcheck := fields["healthcheck"]
	if healthcheck == nil {
		return
	}
	config := lint.mapping(healthcheck, "The healthcheck cannot be read statically.")
	if config == nil {
		return
	}
	if disabled := config["disable"]; disabled != nil && disabled.Tag != "!!bool" {
		lint.skip(disabled, "The healthcheck disable value cannot be read statically.")
		return
	}
	if test := config["test"]; test != nil {
		command := test
		if test.Kind == yaml.SequenceNode && len(test.Content) > 0 {
			command = test.Content[0]
		}
		if command.Kind == yaml.AliasNode || strings.Contains(command.Value, "$") {
			lint.skip(command, "The healthcheck test cannot be read statically.")
			return
		}
	}
	var health map[string]any
	if healthcheck.Decode(&health) != nil {
		lint.skip(healthcheck, "The healthcheck cannot be read statically.")
	} else if !hasStartupHealthcheck(map[string]any{"healthcheck": health}) {
		lint.add(healthcheck, "warning", "missing_healthcheck", "Service declares no enabled Compose healthcheck command.")
	}
}
