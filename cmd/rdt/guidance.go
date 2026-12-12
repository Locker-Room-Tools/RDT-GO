package main

import (
	"errors"
	"fmt"
	"strings"

	"rdt/internal/add"
	"rdt/internal/preset"
)

// Keep the original error chain available to callers and the JSON formatter.
func explainError(err error) error {
	if err == nil {
		return nil
	}
	var missing *preset.UnknownPreset
	var param *preset.UnknownParameter
	var conflict *add.Conflict
	switch {
	case errors.As(err, &missing):
		ids, listErr := preset.List(missing.Dir)
		if listErr != nil {
			return err
		}
		message := fmt.Sprintf("unknown preset %q", missing.ID)
		if match := correction(missing.ID, ids); match != "" {
			message += fmt.Sprintf(". Did you mean %q?", match)
		} else if missing.Dir == "" {
			message += ". Run rdt preset list."
		} else {
			message += ". Check the preset IDs in the selected catalog."
		}
		return &presetLookupError{error: err, message: message}
	case errors.As(err, &param):
		if match := correction(param.Name, param.Choices); match != "" {
			return fmt.Errorf("%w. Did you mean %q?", err, match)
		}
	case errors.As(err, &conflict):
		return fmt.Errorf("%w. %s", err, conflict.Hint)
	}
	return err
}

type presetLookupError struct {
	error
	message string
}

func (e *presetLookupError) Error() string { return e.message }
func (e *presetLookupError) Unwrap() error { return e.error }

// Only suggest a unique close spelling. IDs and parameter names are ASCII.
func correction(input string, choices []string) string {
	if len(input) < 3 {
		return ""
	}
	best := 3
	match := ""
	for _, choice := range choices {
		score := spellingDistance(input, choice)
		if score == 0 {
			return ""
		}
		if score < best {
			best, match = score, choice
		} else if score == best {
			match = ""
		}
	}
	return match
}

// Rank single edits (including adjacent transpositions) before two extra
// trailing letters on a long name, e.g. postgresql for postgres.
func spellingDistance(a, b string) int {
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(a)-len(b) == 2 && len(b) >= 5 && strings.HasPrefix(a, b) {
		return 2
	}
	if len(a)-len(b) > 1 {
		return 3
	}
	for len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	switch {
	case len(a) == 0:
		return 0
	case a[1:] == b:
		return 1
	case len(b) > 0 && a[1:] == b[1:]:
		return 1
	case len(b) > 1 && a[0] == b[1] && a[1] == b[0] && a[2:] == b[2:]:
		return 1
	}
	return 3
}
