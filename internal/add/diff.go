package add

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

func writeDiff(out *bytes.Buffer, name string, original []byte, edits []insertion, exists, secret bool) {
	before := "/dev/null"
	if exists {
		before = diffPath("a/" + name)
	}
	fmt.Fprintf(out, "--- %s\n+++ %s\n", before, diffPath("b/"+name))

	delta := 0
	for i := 0; i < len(edits); {
		edit := edits[i]
		oldLine := bytes.Count(original[:edit.offset], []byte{'\n'})
		inline := edit.offset != 0 && original[edit.offset-1] != '\n'

		if !inline {
			lines := diffLines(edit.data)
			if len(lines) > 0 {
				fmt.Fprintf(out, "@@ -%d,0 +%d,%d @@\n", oldLine, oldLine+delta+1, len(lines))
				printLines(out, '+', lines, secret)
				delta += len(lines)
			}
			i++
			continue
		}

		start := bytes.LastIndexByte(original[:edit.offset], '\n') + 1
		end := len(original)
		if next := bytes.IndexByte(original[edit.offset:], '\n'); next >= 0 {
			end = edit.offset + next + 1
		}

		var changed bytes.Buffer
		cursor := start
		for i < len(edits) && (edits[i].offset < end ||
			edits[i].offset == end && inline && end == len(original) && original[end-1] != '\n') {
			redactOriginal(&changed, original[cursor:edits[i].offset])
			changed.Write(edits[i].data)
			cursor = edits[i].offset
			i++
		}
		redactOriginal(&changed, original[cursor:end])

		lines := diffLines(changed.Bytes())
		fmt.Fprintf(out, "@@ -%d,1 +%d,%d @@\n", oldLine+1, oldLine+delta+1, len(lines))
		printLines(out, '-', [][]byte{original[start:end]}, true)
		printLines(out, '+', lines, secret)
		delta += len(lines) - 1
	}
}

func redactOriginal(out *bytes.Buffer, data []byte) {
	if len(data) == 0 {
		return
	}
	if data[len(data)-1] == '\n' {
		if len(data) > 1 {
			out.WriteString("[redacted]")
		}
		out.WriteByte('\n')
		return
	}
	out.WriteString("[redacted]")
}

func diffLines(data []byte) [][]byte {
	if len(data) == 0 {
		return nil
	}

	lines := bytes.SplitAfter(data, []byte{'\n'})
	if len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func printLines(out *bytes.Buffer, prefix byte, lines [][]byte, redact bool) {
	for _, line := range lines {
		out.WriteByte(prefix)
		if redact {
			out.WriteString("[redacted]\n")
			continue
		}

		out.Write(line)
		if line[len(line)-1] != '\n' {
			out.WriteString("\n\\ No newline at end of file\n")
		}
	}
}

func diffPath(path string) string {
	if strings.ContainsFunc(path, unicode.IsControl) {
		return strconv.Quote(path)
	}
	return path
}
