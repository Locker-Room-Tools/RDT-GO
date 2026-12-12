package main

import (
	"context"
	"errors"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"rdt/internal/add"
	"rdt/internal/preset"
	rpc "rdt/internal/rpcv1"
)

type previewServer struct {
	rpc.UnimplementedRdtPreviewServer
	projectDir string
	catalogDir string
}

func (s previewServer) ListPresets(_ context.Context, _ *rpc.ListPresetsRequest) (*rpc.ListPresetsResponse, error) {
	ids, err := preset.List(s.catalogDir)
	if err != nil {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	return &rpc.ListPresetsResponse{PresetIds: ids}, nil
}

func (s previewServer) DescribePreset(_ context.Context, req *rpc.DescribePresetRequest) (*rpc.DescribePresetResponse, error) {
	if req.GetPresetId() == "" {
		return nil, status.Error(codes.InvalidArgument, "preset_id is required")
	}
	fields, err := preset.Describe(req.GetPresetId(), s.catalogDir)
	if err != nil {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}

	result := &rpc.DescribePresetResponse{PresetId: req.GetPresetId()}
	for _, field := range fields {
		kind := map[string]rpc.ParameterKind{
			"string":  rpc.ParameterKind_PARAMETER_KIND_STRING,
			"boolean": rpc.ParameterKind_PARAMETER_KIND_BOOLEAN,
			"integer": rpc.ParameterKind_PARAMETER_KIND_INTEGER,
		}[field.Type]
		info := &rpc.Parameter{
			Name:       field.Name,
			Kind:       kind,
			Required:   field.Required,
			Secret:     field.Secret,
			HasDefault: field.HasDefault,
			Min:        field.Min,
			Max:        field.Max,
		}
		switch value := field.Default.(type) {
		case string:
			info.DefaultValue = &rpc.ParameterValue{Value: &rpc.ParameterValue_StringValue{StringValue: value}}
		case bool:
			info.DefaultValue = &rpc.ParameterValue{Value: &rpc.ParameterValue_BoolValue{BoolValue: value}}
		case int64:
			info.DefaultValue = &rpc.ParameterValue{Value: &rpc.ParameterValue_Int64Value{Int64Value: value}}
		}
		result.Parameters = append(result.Parameters, info)
	}
	return result, nil
}

func (s previewServer) ValidatePreset(_ context.Context, req *rpc.ValidatePresetRequest) (*rpc.ValidatePresetResponse, error) {
	values, err := decodeParameters(req.GetPresetId(), req.GetParameters())
	if err != nil {
		return nil, err
	}
	if err := add.ValidatePreset(req.GetPresetId(), s.catalogDir, values); err != nil {
		return nil, operationError(err)
	}
	return &rpc.ValidatePresetResponse{PresetId: req.GetPresetId(), Valid: true}, nil
}

func (s previewServer) PreviewAdd(_ context.Context, req *rpc.PreviewAddRequest) (*rpc.PreviewAddResponse, error) {
	if req.GetPresetId() == "" {
		return nil, status.Error(codes.InvalidArgument, "preset_id is required")
	}
	paths, err := add.ComposeFilesInDirectory(s.projectDir, req.GetComposeFile(), req.GetBaseFile())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	overrides, err := decodeParameters(req.GetPresetId(), req.GetParameters())
	if err != nil {
		return nil, err
	}

	plan, err := add.Run(paths, req.GetPresetId(), s.catalogDir, overrides, add.Options{}, true)
	if err != nil {
		return nil, operationError(err)
	}
	return &rpc.PreviewAddResponse{Diff: plan.Diff, Files: fileChanges(plan.Files)}, nil
}

func (s previewServer) PreviewBundle(_ context.Context, req *rpc.PreviewBundleRequest) (*rpc.PreviewBundleResponse, error) {
	paths, err := add.ComposeFilesInDirectory(s.projectDir, req.GetComposeFile(), req.GetBaseFile())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	requests, err := add.ParseCatalogBundle(strings.NewReader(req.GetBundle()), req.GetProfile(), s.catalogDir)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	plan, err := add.RunBundle(paths, s.catalogDir, requests, true)
	if err != nil {
		return nil, operationError(err)
	}
	return &rpc.PreviewBundleResponse{Diff: plan.Diff, Files: fileChanges(plan.Files)}, nil
}

func (s previewServer) PreviewRemove(_ context.Context, req *rpc.PreviewRemoveRequest) (*rpc.PreviewRemoveResponse, error) {
	paths, err := add.ComposeFilesInDirectory(s.projectDir, req.GetComposeFile(), req.GetBaseFile())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	plan, err := add.Remove(paths, req.GetService(), true)
	if err != nil {
		return nil, operationError(err)
	}
	scope := rpc.RemovalScope_REMOVAL_SCOPE_COMPOSE
	if plan.Scope == "override" {
		scope = rpc.RemovalScope_REMOVAL_SCOPE_OVERRIDE
	}

	return &rpc.PreviewRemoveResponse{
		Files: fileChanges(plan.Files), Diff: plan.Diff, Service: plan.Service,
		Scope: scope, ServicePresent: plan.ServicePresent, Dependents: plan.Dependents,
	}, nil
}

func decodeParameters(presetID string, parameters map[string]*rpc.ParameterValue) (map[string]any, error) {
	if presetID == "" {
		return nil, status.Error(codes.InvalidArgument, "preset_id is required")
	}
	overrides := make(map[string]any, len(parameters))
	for name, parameter := range parameters {
		switch value := parameter.GetValue().(type) {
		case *rpc.ParameterValue_StringValue:
			overrides[name] = value.StringValue
		case *rpc.ParameterValue_BoolValue:
			overrides[name] = value.BoolValue
		case *rpc.ParameterValue_Int64Value:
			overrides[name] = value.Int64Value
		default:
			return nil, status.Error(codes.InvalidArgument, "a parameter has no string, boolean or integer value")
		}
	}

	return overrides, nil
}

func operationError(err error) error {
	var failure *add.Failure
	if errors.As(err, &failure) && (failure.Kind == add.PresetFailure || failure.Kind == add.InputFailure) {
		return status.Error(codes.InvalidArgument, err.Error())
	}

	return status.Error(codes.FailedPrecondition, err.Error())
}

func fileChanges(files []add.FileChange) []*rpc.FileChange {
	changes := make([]*rpc.FileChange, 0, len(files))
	for _, file := range files {
		action := rpc.FileAction_FILE_ACTION_CREATE
		if file.Action == "update" {
			action = rpc.FileAction_FILE_ACTION_UPDATE
		}
		changes = append(changes, &rpc.FileChange{Path: file.Path, Action: action})
	}
	return changes
}
