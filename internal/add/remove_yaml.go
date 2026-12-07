package add

import (
	"bytes"
	"errors"
	"slices"

	"go.yaml.in/yaml/v3"
)

type removalEdit struct {
	start       int
	end         int
	replacement []byte
}

func removeServiceEntry(source []byte, root, section, service *yaml.Node, name string) (removalEdit, *yaml.Node, error) {
	index := -1
	for i := 0; i < len(section.Content); i += 2 {
		if section.Content[i].Value == name && section.Content[i+1] == service {
			index = i
			break
		}
	}
	if index < 0 {
		return removalEdit{}, nil, errors.New("cannot locate the explicit service entry")
	}

	edit, err := serviceEntrySpan(source, root, section, index)
	if err != nil {
		return removalEdit{}, nil, err
	}
	data := slices.Concat(source[:edit.start], edit.replacement, source[edit.end:])
	updated, err := parseMapping(data)
	if err != nil || updated == nil {
		return removalEdit{}, nil, errors.New("cannot safely remove the service entry because its YAML layout or anchors are shared")
	}

	expected := *root
	expected.Content = slices.Clone(root.Content)
	sectionCopy := *section
	sectionCopy.Content = slices.Delete(slices.Clone(section.Content), index, index+2)
	expected.Content[slices.Index(root.Content, section)] = &sectionCopy
	if !sameYAMLTree(&expected, updated) {
		return removalEdit{}, nil, errors.New("cannot remove this service entry without changing other YAML")
	}

	return edit, updated, nil
}

func serviceEntrySpan(source []byte, root, section *yaml.Node, index int) (removalEdit, error) {
	key := section.Content[index]
	var next *yaml.Node
	if index+2 < len(section.Content) {
		next = section.Content[index+2]
	}
	if section.Style&yaml.FlowStyle != 0 {
		start := nodeOffset(source, key)
		if next != nil {
			end := nodeOffset(source, next)
			end = trimEntryTrivia(source, lineOffset(source, key.Line+1), end, next.Column-1)
			return removalEdit{start: start, end: end}, nil
		}
		end, err := flowCollectionEnd(source, section, '{', '}')
		if err != nil {
			return removalEdit{}, err
		}
		end = trimEntryTrivia(source, lineOffset(source, key.Line+1), end, key.Column-1)
		return removalEdit{start: start, end: end}, nil
	}

	start := lineOffset(source, key.Line)
	position := nodeOffset(source, key)
	if len(bytes.TrimSpace(source[start:position])) != 0 {
		return removalEdit{}, errors.New("cannot locate a block service key at the start of its line")
	}

	end := len(source)
	if next == nil {
		if i := slices.Index(root.Content, section); i+1 < len(root.Content) {
			next = root.Content[i+1]
		}
	}
	if next != nil {
		end = lineOffset(source, next.Line)
	}
	end = trimEntryTrivia(source, lineOffset(source, key.Line+1), end, key.Column-1)

	edit := removalEdit{start: start, end: end}
	if len(section.Content) == 2 {
		edit.replacement = append(bytes.Clone(source[start:position]), '{', '}')
		if newline := bytes.IndexByte(source[start:end], '\n'); newline >= 0 {
			if newline > 0 && source[start+newline-1] == '\r' {
				edit.replacement = append(edit.replacement, '\r')
			}
			edit.replacement = append(edit.replacement, '\n')
		}
	}
	return edit, nil
}

func trimEntryTrivia(source []byte, floor, end, indent int) int {
	for end > floor {
		lineEnd := end
		if source[lineEnd-1] == '\n' {
			lineEnd--
		}
		lineStart := bytes.LastIndexByte(source[:lineEnd], '\n') + 1
		line := source[lineStart:lineEnd]
		trimmed := bytes.TrimSpace(line)
		if lineStart < floor {
			break
		}
		markerSuffix, marker := bytes.CutPrefix(line, []byte("..."))
		markerSuffix = bytes.TrimSpace(markerSuffix)
		if len(trimmed) == 0 || (marker && (len(markerSuffix) == 0 || markerSuffix[0] == '#')) ||
			(bytes.HasPrefix(trimmed, []byte("#")) && len(line)-len(bytes.TrimLeft(line, " ")) <= indent) {
			end = lineStart
			continue
		}
		break
	}
	return end
}

func flowCollectionEnd(source []byte, collection *yaml.Node, opening, closing byte) (int, error) {
	start, err := flowOpening(source, collection, opening)
	if err != nil {
		return 0, err
	}
	depth := 0
	var quote byte
	for i := start; i < len(source); i++ {
		char := source[i]
		if quote != 0 {
			switch {
			case quote == '"' && char == '\\':
				i++
			case quote == '\'' && char == '\'' && i+1 < len(source) && source[i+1] == '\'':
				i++
			case char == quote:
				quote = 0
			}
			continue
		}

		switch char {
		case '"', '\'':
			if i > start && bytes.ContainsRune([]byte(" \t\r\n{[:,?"), rune(source[i-1])) {
				quote = char
			}
		case '#':
			if i > start && bytes.ContainsRune([]byte(" \t\r\n[{,]"), rune(source[i-1])) {
				i = i + lineOffset(source[i:], 2) - 1
			}
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 && char == closing {
				return i, nil
			}
		}
	}
	return 0, errors.New("cannot locate the end of the flow YAML collection")
}

func sameYAMLTree(a, b *yaml.Node) bool {
	if a.Kind != b.Kind || a.Tag != b.Tag || a.Value != b.Value || a.Anchor != b.Anchor ||
		len(a.Content) != len(b.Content) {
		return false
	}
	return slices.EqualFunc(a.Content, b.Content, sameYAMLTree)
}
