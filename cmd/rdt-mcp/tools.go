package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"rdt/internal/add"
	"rdt/internal/diagnostics"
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

type stackPreviewInput struct {
	Bundle  string `json:"bundle" jsonschema:"Version 1 or 2 preset bundle YAML text, up to 64 KiB"`
	Profile string `json:"profile,omitempty" jsonschema:"Optional version 2 bundle profile"`
	composeInput
}

type removePreviewInput struct {
	Service string `json:"service" jsonschema:"Service with an explicit entry in the selected Compose file"`
	composeInput
}

type diagnoseInput struct {
	composeInput
	DockerProbe bool `json:"docker_probe,omitempty" jsonschema:"Check a local Docker daemon. Defaults to false"`
}

type inspectOutput struct {
	Services []add.ComposeService `json:"services"`
}

type diagnoseOutput struct {
	Checks []diagnostics.DiagnosticCheck `json:"checks"`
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
		func(_ context.Context, _ struct{}) (catalogOutput, error) {
			ids, err := preset.List(config.presetDir)
			return catalogOutput{Presets: ids}, err
		})
	registerTool(server, "preset_show", "Describe the parameters and non-secret defaults of a preset.",
		func(_ context.Context, input presetID) (descriptionOutput, error) {
			parameters, err := preset.Describe(input.Preset, config.presetDir)
			return descriptionOutput{Preset: input.Preset, Parameters: parameters}, err
		})
	registerTool(server, "preset_validate", "Validate typed parameters and render a preset in memory.",
		func(_ context.Context, input presetInput) (validationOutput, error) {
			values, err := input.overrides()
			if err != nil {
				return validationOutput{}, err
			}
			err = add.ValidatePreset(input.Preset, config.presetDir, values)
			return validationOutput{Preset: input.Preset, Valid: err == nil}, err
		})
	registerTool(server, "add_preview", "Preview adding a preset to Compose and show the redacted file changes.",
		func(_ context.Context, input previewInput) (add.ChangeResult, error) {
			paths, err := input.composeFiles(config.projectDir)
			if err != nil {
				return add.ChangeResult{}, err
			}
			values, err := input.overrides()
			if err != nil {
				return add.ChangeResult{}, err
			}

			return add.Run(paths, input.Preset, config.presetDir, values, add.Options{}, true)
		})

	registerTool(server, "stack_preview", "Preview adding a YAML bundle of presets to Compose and show the redacted file changes.",
		func(_ context.Context, input stackPreviewInput) (add.ChangeResult, error) {
			paths, err := input.composeFiles(config.projectDir)
			if err != nil {
				return add.ChangeResult{}, err
			}
			requests, err := add.ParseCatalogBundle(strings.NewReader(input.Bundle), input.Profile, config.presetDir)
			if err != nil {
				return add.ChangeResult{}, err
			}
			return add.RunBundle(paths, config.presetDir, requests, true)
		})

	registerTool(server, "remove_preview", "Preview removing an explicit Compose service entry and report its dependents and whether it remains in the supplied model.",
		func(_ context.Context, input removePreviewInput) (add.RemoveResult, error) {
			paths, err := input.composeFiles(config.projectDir)
			if err != nil {
				return add.RemoveResult{}, err
			}

			return add.Remove(paths, input.Service, true)
		})
	registerTool(server, "compose_inspect", "List Compose service names and their direct depends_on relationships.",
		func(_ context.Context, input composeInput) (inspectOutput, error) {
			services, err := input.inspect(config.projectDir)
			return inspectOutput{Services: services}, err
		})
	registerTool(server, "compose_diagnose", "Check declared Compose dependencies and optionally probe the local Docker daemon.",
		func(ctx context.Context, input diagnoseInput) (diagnoseOutput, error) {
			services, err := input.inspect(config.projectDir)
			if err != nil {
				return diagnoseOutput{}, err
			}
			daemon := diagnostics.DiagnosticCheck{Name: "docker_daemon", Status: diagnostics.DiagnosticSkipped, Message: "Docker probe was not requested."}
			if input.DockerProbe {
				daemon = diagnostics.ProbeProjectDockerDaemon(ctx)
			}
			return diagnoseOutput{Checks: []diagnostics.DiagnosticCheck{checkDependencies(services), daemon}}, nil
		})
	registerTool(server, "cleanup_preview", "List unused RDT-generated project files and environment variable names without deleting them.",
		func(_ context.Context, input composeInput) (add.CleanupPreview, error) {
			paths, err := input.composeFiles(config.projectDir)
			if err != nil {
				return add.CleanupPreview{}, err
			}
			return add.PreviewProjectCleanup(paths)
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
	return add.ComposeFilesInDirectory(projectDir, input.ComposeFile, input.BaseFile)
}

func (input composeInput) inspect(projectDir string) ([]add.ComposeService, error) {
	paths, err := input.composeFiles(projectDir)
	if err != nil {
		return nil, err
	}
	return add.InspectCompose(paths)
}

func checkDependencies(services []add.ComposeService) diagnostics.DiagnosticCheck {
	names := make(map[string]bool, len(services))
	for _, service := range services {
		names[service.Name] = true
	}
	check := diagnostics.DiagnosticCheck{Name: "declared_dependencies", Status: diagnostics.DiagnosticPassed, Message: "All direct dependencies have service declarations."}
	for _, service := range services {
		for _, dependency := range service.DependsOn {
			if !names[dependency] {
				check.Findings = append(check.Findings, service.Name+" -> "+dependency)
			}
		}
	}
	if len(check.Findings) != 0 {
		check.Status, check.Message = diagnostics.DiagnosticFailed, "Some direct dependencies lack service declarations."
	}
	return check
}

func registerTool[In, Out any](server *mcp.Server, name, description string, run func(context.Context, In) (Out, error)) {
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

	server.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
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

		output, err := run(ctx, input)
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
