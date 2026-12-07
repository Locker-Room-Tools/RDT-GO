package main

import (
	"bytes"
	"encoding/json"
	"errors"

	"rdt/internal/add"
	"rdt/internal/preset"
)

type presetRequest struct {
	Preset string `json:"preset"`
}

type validateRequest struct {
	presetRequest
	Params json.RawMessage `json:"params,omitempty"`
}

type composeRequest struct {
	ComposeFile string `json:"compose_file,omitempty"`
	BaseFile    string `json:"base_file,omitempty"`
}

type addRequest struct {
	validateRequest
	composeRequest
}

type removeRequest struct {
	composeRequest
	Service string `json:"service"`
}

type catalogResult struct {
	Presets []string `json:"presets"`
}

type describeResult struct {
	Preset     string                 `json:"preset"`
	Parameters []preset.ParameterInfo `json:"parameters"`
}

type validateResult struct {
	Preset string `json:"preset"`
	Valid  bool   `json:"valid"`
}

func methods(projectDir, presetDir string) map[string]method {
	return map[string]method{
		"v1.preset.list": bind(func(_ struct{}) (catalogResult, error) {
			ids, err := preset.List(presetDir)
			return catalogResult{Presets: ids}, catalogError(err)
		}),
		"v1.preset.show": bind(func(in presetRequest) (describeResult, error) {
			if in.Preset == "" {
				return describeResult{}, invalidParams("preset is required")
			}
			parameters, err := preset.Describe(in.Preset, presetDir)
			return describeResult{Preset: in.Preset, Parameters: parameters}, catalogError(err)
		}),
		"v1.preset.validate": bind(func(in validateRequest) (validateResult, error) {
			overrides, err := in.overrides()
			if err != nil {
				return validateResult{}, err
			}
			err = add.ValidatePreset(in.Preset, presetDir, overrides)
			return validateResult{Preset: in.Preset, Valid: err == nil}, err
		}),
		"v1.compose.addPreview": bind(func(in addRequest) (add.ChangeResult, error) {
			paths, err := in.paths(projectDir)
			if err != nil {
				return add.ChangeResult{}, err
			}
			overrides, err := in.overrides()
			if err != nil {
				return add.ChangeResult{}, err
			}

			return add.Run(paths, in.Preset, presetDir, overrides, true)
		}),
		"v1.compose.removePreview": bind(func(in removeRequest) (add.RemoveResult, error) {
			if in.Service == "" {
				return add.RemoveResult{}, invalidParams("service is required")
			}
			paths, err := in.paths(projectDir)
			if err != nil {
				return add.RemoveResult{}, err
			}

			return add.Remove(paths, in.Service, true)
		}),
	}
}

func (in validateRequest) overrides() (map[string]any, error) {
	if in.Preset == "" {
		return nil, invalidParams("preset is required")
	}
	if len(in.Params) == 0 {
		return nil, nil
	}
	values, err := preset.ParseJSONParams(in.Params)
	if err != nil {
		return nil, invalidParams(err.Error())
	}
	return values, nil
}

func (in composeRequest) paths(projectDir string) (add.ComposeFiles, error) {
	paths, err := add.ComposeFilesInDirectory(projectDir, in.ComposeFile, in.BaseFile)
	if err != nil {
		return paths, invalidParams(err.Error())
	}
	return paths, nil
}

func bind[In, Out any](run func(In) (Out, error)) method {
	return func(params json.RawMessage) (any, *rpcError) {
		var in In
		if len(params) != 0 {
			if !bytes.HasPrefix(bytes.TrimSpace(params), []byte("{")) {
				return nil, invalidParams("params must be a named object")
			}
			decoder := json.NewDecoder(bytes.NewReader(params))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&in); err != nil {
				return nil, invalidParams("invalid or unknown method parameters")
			}
		}

		out, err := run(in)
		if err == nil {
			return out, nil
		}

		var invalid *rpcError
		if errors.As(err, &invalid) {
			return nil, invalid
		}
		var failure *add.Failure
		if errors.As(err, &failure) {
			return nil, &rpcError{Code: -32000, Message: failure.Error(), Data: &errorData{Code: string(failure.Kind)}}
		}
		return nil, &rpcError{Code: -32603, Message: "Internal error"}
	}
}

func invalidParams(message string) *rpcError {
	return &rpcError{Code: -32602, Message: message}
}

func catalogError(err error) error {
	if err == nil {
		return nil
	}
	return &add.Failure{Kind: add.CatalogFailure, Err: err}
}
