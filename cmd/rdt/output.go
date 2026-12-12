package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"rdt/internal/add"
)

type commandResult interface {
	writeText(io.Writer) error
}

type jsonResponse struct {
	SchemaVersion int           `json:"schema_version"`
	OK            bool          `json:"ok"`
	Result        commandResult `json:"result,omitempty"`
	Error         *jsonFailure  `json:"error,omitempty"`
}

type jsonFailure struct {
	Code    add.FailureKind `json:"code"`
	Message string          `json:"message"`
}

// reportedError signals that the CLI has already written the failure response.
type reportedError struct {
	error
	exitCode int
}

func invalidArguments(message string) error {
	return &add.Failure{Kind: add.InputFailure, Err: errors.New(message)}
}

func writeJSONResponse(out io.Writer, result commandResult, err error) error {
	response := jsonResponse{SchemaVersion: 1, OK: err == nil, Result: result}
	exitCode := 1
	if err != nil {
		code := add.FailureKind("operation_error")
		var failure *add.Failure
		if errors.As(err, &failure) {
			code = failure.Kind
		}
		if code == add.InputFailure {
			exitCode = 2
		}
		response.Error = &jsonFailure{Code: code, Message: err.Error()}
	}

	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	if writeErr := encoder.Encode(response); writeErr != nil {
		return writeErr
	}
	if err != nil {
		return &reportedError{error: err, exitCode: exitCode}
	}
	return nil
}

type helpResult struct {
	Usage string `json:"usage"`
}

func (r helpResult) writeText(out io.Writer) error {
	_, err := fmt.Fprintln(out, r.Usage)
	return err
}

type validationResult struct {
	Preset string `json:"preset"`
	Valid  bool   `json:"valid"`
}

func (r validationResult) writeText(out io.Writer) error {
	_, err := fmt.Fprintf(out, "Preset %q is valid.\n", r.Preset)
	return err
}

type changeResult struct {
	add.ChangeResult
	launchCommand string
	paths         add.ComposeFiles
	added         []string
}

func (r changeResult) writeText(out io.Writer) error {
	if report := portReport(r.ChangeResult); report != "" {
		if _, err := io.WriteString(out, report); err != nil {
			return err
		}
	}
	if r.Status == add.Applied {
		if len(r.added) != 0 && isTerminal(out) {
			if _, err := io.WriteString(out, r.summary()); err != nil {
				return err
			}
		}
		if r.PostAdd != "" {
			if _, err := fmt.Fprintln(out, r.PostAdd); err != nil {
				return err
			}
		}
		if r.launchCommand != "" {
			_, err := fmt.Fprintf(out, "%s up\n%s up -d\n", r.launchCommand, r.launchCommand)
			return err
		}
	}
	if r.Status != add.Planned {
		return nil
	}
	if r.Network != "" {
		if _, err := fmt.Fprintf(out, "Network %q\n", r.Network); err != nil {
			return err
		}
	}
	if r.DataMount != nil {
		if _, err := fmt.Fprintln(out, dataMountLabel(*r.DataMount)); err != nil {
			return err
		}
	}
	_, err := io.WriteString(out, r.Diff)
	return err
}

func dataMountLabel(mount add.DataMount) string {
	return fmt.Sprintf("Data mount (%s) %q", mount.Kind, mount.Source)
}

type networkListResult struct {
	Networks []string `json:"networks"`
}

func (r networkListResult) writeText(out io.Writer) error {
	for _, name := range r.Networks {
		if _, err := fmt.Fprintln(out, networkLabel(name)); err != nil {
			return err
		}
	}
	return nil
}

func networkLabel(name string) string {
	quoted := strconv.Quote(name)
	if strings.TrimSpace(name) == name && quoted[1:len(quoted)-1] == name {
		return name
	}
	return quoted
}

func mutationResult(result add.ChangeResult, err error) (commandResult, error) {
	if err != nil && result.Status != add.Applied {
		return nil, err
	}
	return changeResult{ChangeResult: result}, err
}

type versionResult struct {
	Version string `json:"version"`
}

func (r versionResult) writeText(out io.Writer) error {
	_, err := fmt.Fprintf(out, "rdt %s\n", r.Version)
	return err
}
