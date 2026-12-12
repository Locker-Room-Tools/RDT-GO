package main

import (
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"rdt/internal/add"
)

// Restrict report locations to the checkout. Do not expose host paths in CI.
func sarifPath(file string) (string, bool) {
	if strings.Contains("/"+filepath.ToSlash(file)+"/", "/../") || strings.HasSuffix(filepath.ToSlash(file), "/") {
		return "", false
	}
	if filepath.IsAbs(file) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", false
		}
		file, err = filepath.Rel(cwd, file)
		if err != nil {
			return "", false
		}
	}
	name := filepath.Clean(file)
	return name, filepath.IsLocal(name) && name != "." && !strings.ContainsAny(filepath.ToSlash(name), "\\:")
}

func sarifLocation(source add.LintLocation) map[string]any {
	path := url.URL{Path: filepath.ToSlash(source.File)}
	return map[string]any{
		"physicalLocation": map[string]any{
			"artifactLocation": map[string]string{"uri": path.String()},
			"region":           map[string]int{"startLine": max(1, source.Line), "startColumn": max(1, source.Column)},
		},
	}
}

func writeSARIF(out io.Writer, findings []add.LintFinding) error {
	rules := []map[string]string{}
	results := make([]map[string]any, 0, len(findings))
	seen := make(map[string]bool)
	for _, finding := range findings {
		if !seen[finding.Code] {
			rules = append(rules, map[string]string{"id": finding.Code})
			seen[finding.Code] = true
		}
		result := map[string]any{
			"ruleId":    finding.Code,
			"level":     finding.Severity,
			"message":   map[string]string{"text": finding.Message},
			"locations": []any{sarifLocation(finding.Location)},
		}
		if finding.Related != nil {
			related := sarifLocation(*finding.Related)
			related["id"] = 1
			related["message"] = map[string]string{"text": "Related declaration."}
			result["relatedLocations"] = []any{related}
		}
		results = append(results, result)
	}
	driver := map[string]any{"name": "RDT Compose lint", "rules": rules}
	run := map[string]any{"tool": map[string]any{"driver": driver}, "results": results, "columnKind": "unicodeCodePoints"}
	return json.NewEncoder(out).Encode(map[string]any{"version": "2.1.0", "runs": []any{run}})
}
