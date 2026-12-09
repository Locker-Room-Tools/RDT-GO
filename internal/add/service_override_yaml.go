package add

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"sort"

	"go.yaml.in/yaml/v3"
)

func replaceServiceFields(original []byte, root, services, service, fields *yaml.Node) ([]byte, []composeEdit, error) {
	source := bytes.TrimPrefix(original, bom)
	additions := &yaml.Node{Kind: yaml.MappingNode}
	expectedService := *service
	expectedService.Content = slices.Clone(service.Content)
	var edits []composeEdit
	for i := 0; i < len(fields.Content); i += 2 {
		key, value := fields.Content[i], fields.Content[i+1]
		old, err := lookup(service, key.Value)
		if err != nil {
			return nil, nil, err
		}
		if old == nil {
			additions.Content = append(additions.Content, key, value)
			continue
		}

		index := slices.Index(service.Content, old)
		if index < 0 || old.Kind == yaml.AliasNode || (old.Anchor != "" && referencesAnchor(root, old)) {
			return nil, nil, fmt.Errorf("cannot safely replace inherited or shared %q in the override", key.Value)
		}
		if old.Kind != value.Kind && old.Tag != "!!null" {
			return nil, nil, fmt.Errorf("cannot safely replace %q with this YAML layout", key.Value)
		}

		fieldEdits, err := overrideValueEdits(source, index, key, value, service, services, root)
		if err != nil {
			return nil, nil, fmt.Errorf("cannot safely replace %q: %w", key.Value, err)
		}
		edits = append(edits, fieldEdits...)
		expectedService.Content[index] = value
	}
	if len(additions.Content) != 0 {
		edit, err := insertEntries(source, service, additions)
		if err != nil {
			return nil, nil, err
		}
		edits = append([]composeEdit{edit}, edits...)
		expectedService.Content = append(additions.Content, expectedService.Content...)
	}

	for i := range edits {
		edits[i].offset += len(original) - len(source)
	}
	merged, edits, err := renderComposeEdits(original, edits)
	if err != nil {
		return nil, nil, errors.New("cannot safely replace override fields with this YAML layout or shared anchors")
	}
	actual, err := parseMapping(merged)
	expectedServices := *services
	expectedServices.Content = slices.Clone(services.Content)
	expectedServices.Content[slices.Index(services.Content, service)] = &expectedService
	expected := *root
	expected.Content = slices.Clone(root.Content)
	expected.Content[slices.Index(root.Content, services)] = &expectedServices
	if err != nil || actual == nil || !sameYAMLTree(&expected, actual) {
		return nil, nil, errors.New("cannot replace these override fields without changing other YAML")
	}
	return merged, edits, nil
}

func overrideValueEdits(source []byte, index int, key, value *yaml.Node, mappings ...*yaml.Node) ([]composeEdit, error) {
	mapping := mappings[0]
	oldKey, old := mapping.Content[index-1], mapping.Content[index]
	flow := mapping.Style&yaml.FlowStyle != 0
	fragment := yamlMapping(key.Value, value)
	if flow {
		fragment.Style = yaml.FlowStyle
	}
	encoded, err := yaml.Marshal(fragment)
	if err != nil {
		return nil, err
	}
	encoded = bytes.TrimSpace(encoded)
	if flow {
		encoded = encoded[1 : len(encoded)-1]
	}
	_, data, ok := bytes.Cut(encoded, []byte(": "))
	if !ok {
		return nil, errors.New("cannot encode the replacement value")
	}

	start := nodeOffset(source, old)
	if old.Kind == yaml.ScalarNode && old.Tag == "!!null" && old.Value == "" && old.Style == 0 && old.Anchor == "" {
		return []composeEdit{{offset: start, data: append([]byte(" "), data...)}}, nil
	}

	limit := len(source)
	entryIndex := index
	for i, parent := range mappings {
		if i > 0 {
			entryIndex = slices.Index(parent.Content, mappings[i-1])
		}
		if entryIndex+1 < len(parent.Content) {
			next := parent.Content[entryIndex+1]
			limit = lineOffset(source, next.Line)
			if flow && i == 0 {
				limit = nodeOffset(source, next)
			}
			break
		}
	}
	if flow && index+1 == len(mapping.Content) {
		limit, err = flowCollectionEnd(source, mapping, '{', '}')
		if err != nil {
			return nil, err
		}
	}
	if start >= limit {
		return nil, errors.New("cannot locate the YAML value")
	}

	end := limit
	switch {
	case old.Kind == yaml.SequenceNode && old.Style&yaml.FlowStyle != 0:
		end, err = flowCollectionEnd(source[:limit], old, '[', ']')
		end++
	case old.Kind == yaml.MappingNode && old.Style&yaml.FlowStyle != 0:
		end, err = flowCollectionEnd(source[:limit], old, '{', '}')
		end++
	case old.Style&yaml.SingleQuotedStyle != 0:
		end, err = quotedValueEnd(source[:limit], old, '\'')
	case old.Style&yaml.DoubleQuotedStyle != 0:
		end, err = quotedValueEnd(source[:limit], old, '"')
	case !flow:
		end = trimEntryTrivia(source, lineOffset(source, old.Line+1), end, len(source))
		last := old
		for len(last.Content) != 0 {
			last = last.Content[len(last.Content)-1]
		}
		if last.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 && end < limit {
			end = trimBlockScalarTrivia(source, mappings[len(mappings)-1], end, limit)
		}
	}
	if err != nil || end <= start {
		return nil, errors.New("cannot locate the end of the YAML value")
	}

	var body *composeEdit
	if old.Style&(yaml.FlowStyle|yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) == 0 {
		if old.LineComment != "" {
			commentLimit := end
			if old.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
				commentLimit = lineOffset(source, old.Line+1)
			}
			if comment := bytes.LastIndex(source[start:commentLimit], []byte(old.LineComment)); comment >= 0 {
				if commentLimit < end {
					body = &composeEdit{offset: commentLimit, remove: end - commentLimit}
				}
				end = start + comment
			}
		}
		if flow {
			if stop := bytes.IndexByte(source[start:end], ','); stop >= 0 {
				end = start + stop
			}
		}
		end = start + len(bytes.TrimRight(source[start:end], " \t\r\n"))
	}

	if old.Line > oldKey.Line {
		before := bytes.TrimRight(source[nodeOffset(source, oldKey):start], " \t\r\n")
		if bytes.HasSuffix(before, []byte(":")) && oldKey.LineComment == "" && old.HeadComment == "" {
			start = nodeOffset(source, oldKey) + len(before)
			data = append([]byte(" "), data...)
		} else if old.Column <= oldKey.Column {
			data = append(bytes.Repeat([]byte(" "), oldKey.Column-old.Column+2), data...)
		}
	}
	edits := []composeEdit{{offset: start, data: data, remove: end - start}}
	if body != nil {
		edits = append(edits, *body)
	}
	return edits, nil
}

func trimBlockScalarTrivia(source []byte, root *yaml.Node, start, limit int) int {
	offsets := []int{start}
	for line := range bytes.Lines(source[start:limit]) {
		offsets = append(offsets, offsets[len(offsets)-1]+len(line))
	}
	// Removing fewer trailing lines preserves the scalar once its full value is present.
	boundary := sort.Search(len(offsets)-1, func(i int) bool {
		parsed, err := parseMapping(slices.Concat(source[:offsets[i]], source[limit:]))
		return err == nil && parsed != nil && sameYAMLTree(root, parsed)
	})
	return offsets[boundary]
}

func quotedValueEnd(source []byte, node *yaml.Node, quote byte) (int, error) {
	start, err := flowOpening(source, node, quote)
	if err != nil {
		return 0, err
	}
	for i := start + 1; i < len(source); i++ {
		switch {
		case quote == '"' && source[i] == '\\':
			i++
		case quote == '\'' && source[i] == quote && i+1 < len(source) && source[i+1] == quote:
			i++
		case source[i] == quote:
			return i + 1, nil
		}
	}
	return 0, errors.New("unterminated quoted YAML value")
}
