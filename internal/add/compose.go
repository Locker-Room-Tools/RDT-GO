package add

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

type composeEdit struct {
	offset int
	data   []byte
	remove int
}

func validateFragment(fragment []byte) (*yaml.Node, error) {
	incoming, err := parseMapping(fragment)
	if err != nil {
		return nil, fmt.Errorf("preset Compose fragment: %w", err)
	}
	if incoming == nil {
		return nil, errors.New("preset Compose fragment is empty")
	}

	serviceCount := 0
	if err := eachEntry(incoming, func(key, section *yaml.Node) error {
		switch key.Value {
		case "services", "volumes", "networks", "configs", "secrets":
		default:
			return fmt.Errorf("unsupported preset Compose section %q", key.Value)
		}

		if err := eachEntry(section, func(entry, definition *yaml.Node) error {
			if entry.Tag == "!!merge" {
				return errors.New("a preset section cannot introduce a merge key")
			}

			if key.Value == "services" {
				if definition.Kind == yaml.AliasNode {
					definition = definition.Alias
				}
				if entry.Value == "" || definition.Kind != yaml.MappingNode {
					return errors.New("a preset service needs a name and a mapping")
				}
				serviceCount++
			}
			return nil
		}); err != nil {
			return fmt.Errorf("section %q: %w", key.Value, err)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	if serviceCount != 1 {
		return nil, errors.New("preset must define exactly one Compose service")
	}
	return incoming, nil
}

var bom = []byte{0xef, 0xbb, 0xbf}

func mergeCompose(original, fragment []byte, base *composeSnapshot, newDataVolume string) ([]byte, []composeEdit, error) {
	incoming, err := validateFragment(fragment)
	if err != nil {
		return nil, nil, err
	}
	return mergeComposeMapping(original, fragment, incoming, base, newDataVolume)
}

func mergeComposeMapping(original, fragment []byte, incoming *yaml.Node, base *composeSnapshot, newDataVolume string) ([]byte, []composeEdit, error) {
	if bytes.HasPrefix(original, bom) {
		merged, edits, err := mergeComposeMapping(original[len(bom):], fragment, incoming, base, newDataVolume)
		for i := range edits {
			edits[i].offset += len(bom)
		}
		return append(bom, merged...), edits, err
	}

	current, err := parseMapping(original)
	if err != nil {
		return nil, nil, fmt.Errorf("existing Compose: %w", err)
	}

	var edits []composeEdit
	if base != nil {
		if hasMergeDirective(incoming) {
			return nil, nil, errors.New("override additions cannot use !reset or !override in preset templates")
		}
		if newDataVolume != "" && current != nil {
			for i := 0; i < len(incoming.Content); i += 2 {
				section := incoming.Content[i+1]
				if incoming.Content[i].Value == "volumes" && len(section.Content) == 2 && section.Content[0].Value == newDataVolume {
					edits, err = maskedDataVolumeEdits(original, current, section)
					if err != nil {
						return nil, nil, err
					}
					if len(edits) > 0 {
						incoming.Content = slices.Delete(incoming.Content, i, i+2)
					}
					break
				}
			}
		}
		if err := checkOverride(*base, current, incoming); err != nil {
			return nil, nil, err
		}
	}

	if current == nil {
		if len(original) > 0 && original[len(original)-1] != '\n' {
			fragment = append([]byte{'\n'}, fragment...)
		}
		edits = append(edits, composeEdit{offset: len(original), data: fragment})
	} else {
		missing := &yaml.Node{Kind: yaml.MappingNode}
		err = eachEntry(incoming, func(key, section *yaml.Node) error {
			target, err := lookup(current, key.Value)
			if err != nil {
				return err
			}
			if target == nil {
				missing.Content = append(missing.Content, key, section)
				return nil
			}

			if !slices.Contains(current.Content, target) {
				return fmt.Errorf("cannot extend inherited Compose section %q", key.Value)
			}
			if target.Kind != yaml.MappingNode {
				return fmt.Errorf("existing Compose section %q must be an editable mapping", key.Value)
			}
			if base != nil && target.Tag == "!reset" {
				return fmt.Errorf("cannot add to a reset Compose section %q", key.Value)
			}

			if err := checkEntryConflicts(key.Value, target, section); err != nil {
				return err
			}

			if len(section.Content) != 0 {
				edit, err := insertEntries(original, target, section)
				if err != nil {
					return err
				}
				edits = append(edits, edit)
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}

		if len(missing.Content) != 0 {
			edit, err := insertEntries(original, current, missing)
			if err != nil {
				return nil, nil, err
			}
			edits = append(edits, edit)
		}
	}

	return renderComposeEdits(original, edits)
}

func renderComposeEdits(original []byte, edits []composeEdit) ([]byte, []composeEdit, error) {
	slices.SortFunc(edits, func(a, b composeEdit) int { return a.offset - b.offset })
	var merged bytes.Buffer
	cursor := 0
	for _, edit := range edits {
		if edit.offset < cursor || edit.offset > len(original) || edit.remove < 0 || edit.remove > len(original)-edit.offset {
			return nil, nil, errors.New("overlapping or invalid Compose edits")
		}
		merged.Write(original[cursor:edit.offset])
		merged.Write(edit.data)
		cursor = edit.offset + edit.remove
	}
	merged.Write(original[cursor:])

	if _, err := parseMapping(merged.Bytes()); err != nil {
		return nil, nil, fmt.Errorf("merged Compose: %w", err)
	}
	return merged.Bytes(), edits, nil
}

func checkOverride(base composeSnapshot, override, incoming *yaml.Node) error {
	baseRoot, err := parseOverrideBase(base, override)
	if err != nil {
		return err
	}
	if baseRoot == nil {
		return nil
	}

	if err := eachEntry(incoming, func(key, section *yaml.Node) error {
		target, err := lookup(baseRoot, key.Value)
		if err != nil || target == nil {
			return err
		}
		if target.Kind == yaml.AliasNode {
			target = target.Alias
		}
		if target.Kind != yaml.MappingNode {
			return fmt.Errorf("expected a mapping in section %q", key.Value)
		}
		return checkEntryConflicts(key.Value, target, section)
	}); err != nil {
		return fmt.Errorf("base Compose %q: %w", base.name, err)
	}
	return nil
}

func parseOverrideBase(base composeSnapshot, override *yaml.Node) (*yaml.Node, error) {
	baseRoot, err := parseMapping(base.data)
	if err != nil {
		return nil, fmt.Errorf("base Compose %q: %w", base.name, err)
	}

	for _, root := range []*yaml.Node{baseRoot, override} {
		if root == nil {
			continue
		}

		include, err := lookup(root, "include")
		if err != nil {
			return nil, err
		}
		if include != nil {
			return nil, errors.New("--base cannot check Compose files with a top-level include")
		}
	}
	return baseRoot, nil
}

func hasMergeDirective(node *yaml.Node) bool {
	if node.Tag == "!reset" || node.Tag == "!override" {
		return true
	}
	return slices.ContainsFunc(node.Content, hasMergeDirective)
}

func checkEntryConflicts(section string, existing, incoming *yaml.Node) error {
	return eachEntry(incoming, func(entry, _ *yaml.Node) error {
		match, err := lookup(existing, entry.Value)
		if err != nil {
			return err
		}
		if match != nil {
			message := fmt.Sprintf("entry %q already exists in Compose %s", entry.Value, section)
			if section == "services" {
				return &Conflict{Message: message, Hint: "Check for duplicate services. For multiple instances, use distinct names in a v2 bundle."}
			}
			return errors.New(message)
		}
		return nil
	})
}

type duplicateYAMLAnchor struct {
	node *yaml.Node
}

func (err *duplicateYAMLAnchor) Error() string {
	return fmt.Sprintf("duplicate YAML anchor %q", err.node.Anchor)
}

func parseMapping(data []byte) (*yaml.Node, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		return nil, err
	}
	if err := decoder.Decode(&yaml.Node{}); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("multiple YAML documents")
	}

	anchors := make(map[string]bool)
	var check func(*yaml.Node) error
	check = func(node *yaml.Node) error {
		if node.Anchor != "" {
			if anchors[node.Anchor] {
				return &duplicateYAMLAnchor{node: node}
			}
			anchors[node.Anchor] = true
		}

		if node.Kind == yaml.MappingNode {
			seen := make(map[string]bool)
			for i := 0; i < len(node.Content); i += 2 {
				key := node.Content[i]
				if key.Kind != yaml.ScalarNode {
					continue
				}
				name := key.Tag + "\x00" + key.Value
				if seen[name] {
					return fmt.Errorf("duplicate YAML key %q at line %d", key.Value, key.Line)
				}
				seen[name] = true
			}
		}

		for _, child := range node.Content {
			if err := check(child); err != nil {
				return err
			}
		}
		return nil
	}

	root := doc.Content[0]
	if err := check(root); err != nil {
		return nil, err
	}
	if err := eachEntry(root, func(_, _ *yaml.Node) error { return nil }); err != nil {
		return nil, err
	}
	return root, nil
}

func eachEntry(mapping *yaml.Node, visit func(key, value *yaml.Node) error) error {
	if mapping.Kind != yaml.MappingNode {
		return errors.New("expected a YAML mapping")
	}

	for i := 0; i < len(mapping.Content); i += 2 {
		key := mapping.Content[i]
		if key.Tag != "!!str" && key.Tag != "!!merge" {
			return errors.New("expected a string YAML key")
		}

		if err := visit(key, mapping.Content[i+1]); err != nil {
			return err
		}
	}
	return nil
}

// Follow YAML merges when checking names so an inherited entry is never shadowed.
func lookup(mapping *yaml.Node, name string) (*yaml.Node, error) {
	visited := make(map[*yaml.Node]bool)
	var found *yaml.Node
	var search func(*yaml.Node) error
	search = func(node *yaml.Node) error {
		if visited[node] {
			return nil
		}
		visited[node] = true

		switch node.Kind {
		case yaml.AliasNode:
			return search(node.Alias)
		case yaml.SequenceNode:
			for _, child := range node.Content {
				if err := search(child); err != nil {
					return err
				}
			}
			return nil
		default:
			var inherited *yaml.Node
			if err := eachEntry(node, func(key, value *yaml.Node) error {
				switch {
				case key.Tag == "!!merge":
					inherited = value
				case key.Value == name && found == nil:
					found = value
				}
				return nil
			}); err != nil {
				return err
			}

			if found == nil && inherited != nil {
				return search(inherited)
			}
			return nil
		}
	}

	err := search(mapping)
	return found, err
}

func insertEntries(original []byte, target, addition *yaml.Node) (composeEdit, error) {
	node := *addition
	if target.Style&yaml.FlowStyle != 0 {
		node.Style = yaml.FlowStyle
		// In flow syntax, a parent's position can point to its tag or anchor.
		offset, err := flowOpening(original, target, '{')
		if err != nil {
			return composeEdit{}, err
		}

		var withoutComments func(*yaml.Node) *yaml.Node
		withoutComments = func(input *yaml.Node) *yaml.Node {
			result := *input
			result.HeadComment, result.LineComment, result.FootComment = "", "", ""
			result.Content = nil
			for _, child := range input.Content {
				result.Content = append(result.Content, withoutComments(child))
			}
			return &result
		}

		data, err := yaml.Marshal(withoutComments(&node))
		if err != nil {
			return composeEdit{}, err
		}

		data = bytes.TrimSpace(data)
		if len(data) < 2 || data[0] != '{' || data[len(data)-1] != '}' {
			return composeEdit{}, errors.New("cannot encode flow YAML entries")
		}
		data = data[1 : len(data)-1]
		if len(target.Content) != 0 {
			data = append(data, ',', ' ')
		}
		return composeEdit{offset: offset + 1, data: data}, nil
	}

	first := target.Content[0]
	offset := lineOffset(original, first.Line)
	indent := strings.Repeat(" ", first.Column-1)
	if !bytes.HasPrefix(original[offset:], []byte(indent)) {
		return composeEdit{}, errors.New("unsupported Compose mapping indentation")
	}

	// Keep leading comments with the entry they described.
	for offset > 0 {
		previous := bytes.LastIndexByte(original[:offset-1], '\n') + 1
		line := original[previous : offset-1]
		if !bytes.HasPrefix(line, []byte(indent+"#")) {
			break
		}
		offset = previous
	}

	var encoded bytes.Buffer
	encoder := yaml.NewEncoder(&encoded)
	encoder.SetIndent(2)
	if err := encoder.Encode(&node); err != nil {
		return composeEdit{}, err
	}

	newline := "\n"
	if end := bytes.IndexByte(original[offset:], '\n'); end > 0 && original[offset+end-1] == '\r' {
		newline = "\r\n"
	}
	var data strings.Builder
	for _, line := range strings.Split(strings.TrimSuffix(encoded.String(), "\n"), "\n") {
		if line != "" {
			data.WriteString(indent)
			data.WriteString(line)
		}
		data.WriteString(newline)
	}

	return composeEdit{offset: offset, data: []byte(data.String())}, nil
}

func lineOffset(data []byte, line int) int {
	offset := 0
	for number := 1; number < line; number++ {
		next := bytes.IndexByte(data[offset:], '\n')
		if next < 0 {
			return len(data)
		}
		offset += next + 1
	}
	return offset
}

func nodeOffset(data []byte, node *yaml.Node) int {
	offset := lineOffset(data, node.Line)
	for range node.Column - 1 {
		_, size := utf8.DecodeRune(data[offset:])
		offset += size
	}
	return offset
}

func flowOpening(data []byte, node *yaml.Node, opening byte) (int, error) {
	offset := nodeOffset(data, node)

	// Skip the collection's optional anchor/tag and whitespace.
	for offset < len(data) && data[offset] != opening {
		switch data[offset] {
		case ' ', '\t', '\r', '\n':
			offset++
		case '&', '!':
			for offset < len(data) && data[offset] != opening && !strings.ContainsRune(" \t\r\n", rune(data[offset])) {
				offset++
			}
		case '#':
			offset = lineOffset(data[offset:], 2) + offset
		default:
			return 0, errors.New("cannot locate flow YAML collection")
		}
	}

	if offset == len(data) {
		return 0, errors.New("cannot locate flow YAML collection")
	}
	return offset, nil
}
