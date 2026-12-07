package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"rdt/internal/add"
	"rdt/internal/preset"
)

type presetID struct {
	Preset string `json:"preset" jsonschema:"Preset ID from the selected catalog"`
}

type presetInput struct {
	presetID
	Params json.RawMessage `json:"params,omitempty" jsonschema:"Typed parameter overrides defined by the preset manifest"`
}

type composeInput struct {
	ComposeFile string `json:"compose_file,omitempty" jsonschema:"Compose file name within the configured project directory. Defaults to compose.yaml"`
	BaseFile    string `json:"base_file,omitempty" jsonschema:"Optional base Compose file name. Requires an explicit compose_file for the override"`
}

type previewInput struct {
	presetInput
	composeInput
}

type removePreviewInput struct {
	Service string `json:"service" jsonschema:"Service with an explicit entry in the selected Compose file"`
	composeInput
}

type catalogOutput struct {
	Presets []string `json:"presets"`
}

type descriptionOutput struct {
	Preset     string                 `json:"preset"`
	Parameters []preset.ParameterInfo `json:"parameters"`
}

type validationOutput struct {
	Preset string `json:"preset"`
	Valid  bool   `json:"valid"`
}

func newServer(config settings) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "rdt-mcp", Version: "dev"}, nil)

	registerTool(server, "preset_list", "List preset IDs in the selected catalog.",
		func(_ struct{}) (catalogOutput, error) {
			ids, err := preset.List(config.presetDir)
			return catalogOutput{Presets: ids}, err
		})
	registerTool(server, "preset_show", "Describe the parameters and non-secret defaults of a preset.",
		func(input presetID) (descriptionOutput, error) {
			parameters, err := preset.Describe(input.Preset, config.presetDir)
			return descriptionOutput{Preset: input.Preset, Parameters: parameters}, err
		})
	registerTool(server, "preset_validate", "Validate typed parameters and render a preset in memory.",
		func(input presetInput) (validationOutput, error) {
			values, err := input.overrides()
			if err != nil {
				return validationOutput{}, err
			}
			err = add.ValidatePreset(input.Preset, config.presetDir, values)
			return validationOutput{Preset: input.Preset, Valid: err == nil}, err
		})
	registerTool(server, "add_preview", "Preview adding a preset to Compose and show the redacted file changes.",
		func(input previewInput) (add.ChangeResult, error) {
			paths, err := input.composeFiles(config.projectDir)
			if err != nil {
				return add.ChangeResult{}, err
			}
			values, err := input.overrides()
			if err != nil {
				return add.ChangeResult{}, err
			}

			return add.Run(paths, input.Preset, config.presetDir, values, true)
		})

	registerTool(server, "remove_preview", "Preview removing an explicit Compose service entry and report its dependents and whether it remains in the supplied model.",
		func(input removePreviewInput) (add.RemoveResult, error) {
			paths, err := input.composeFiles(config.projectDir)
			if err != nil {
				return add.RemoveResult{}, err
			}

			return add.Remove(paths, input.Service, true)
		})

	return server
}

func (input presetInput) overrides() (map[string]any, error) {
	if len(input.Params) == 0 {
		return nil, nil
	}
	return preset.ParseJSONParams(input.Params)
}

func (input composeInput) composeFiles(projectDir string) (add.ComposeFiles, error) {
	paths := add.ComposeFiles{}
	if input.ComposeFile == "" {
		if input.BaseFile != "" {
			return paths, errors.New("base_file requires an explicit compose_file")
		}
		input.ComposeFile = "compose.yaml"
	}

	if !composeFileName(input.ComposeFile) || (input.BaseFile != "" && !composeFileName(input.BaseFile)) {
		return paths, errors.New("use only file names in the configured project directory for Compose paths")
	}
	paths.Output = filepath.Join(projectDir, input.ComposeFile)
	if input.BaseFile != "" {
		paths.Base = filepath.Join(projectDir, input.BaseFile)
	}
	return paths, nil
}

func composeFileName(name string) bool {
	return name != "." && filepath.IsLocal(name) && !strings.ContainsAny(name, `/\`)
}

func registerTool[In, Out any](server *mcp.Server, name, description string, run func(In) (Out, error)) {
	schema, err := jsonschema.For[In](&jsonschema.ForOptions{
		TypeSchemas: map[reflect.Type]*jsonschema.Schema{
			reflect.TypeFor[json.RawMessage](): {
				Type: "object",
				AdditionalProperties: &jsonschema.Schema{AnyOf: []*jsonschema.Schema{
					{Type: "string"},
					{Type: "boolean"},
					{Type: "integer"},
				}},
			},
		},
	})
	if err != nil {
		panic(err)
	}
	openWorld := false
	tool := &mcp.Tool{
		Name:        name,
		Description: description,
		InputSchema: schema,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &openWorld},
	}

	server.AddTool(tool, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var input In
		if data := req.Params.Arguments; len(data) != 0 {
			if len(data) > 2*preset.MaxJSONParamsBytes {
				return toolError(errors.New("tool arguments exceed 128 KiB")), nil
			}
			if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
				return toolError(errors.New("tool arguments must be a JSON object")), nil
			}

			// Decode the original arguments so the shared parser sees duplicate keys and exact numbers.
			decoder := json.NewDecoder(bytes.NewReader(data))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&input); err != nil {
				return toolError(errors.New("invalid or unknown tool arguments")), nil
			}
		}

		output, err := run(input)
		if err != nil {
			return toolError(err), nil
		}
		data, err := json.Marshal(output)
		if err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{
			StructuredContent: json.RawMessage(data),
			Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		}, nil
	})
}

func toolError(err error) *mcp.CallToolResult {
	result := new(mcp.CallToolResult)
	result.SetError(err)
	return result
}
