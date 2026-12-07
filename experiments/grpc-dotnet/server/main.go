package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"rdt/internal/add"
	"rdt/internal/preset"

	"rdt/experiments/grpcdotnet/rpc"
)

type previewServer struct {
	rpc.UnimplementedRdtPreviewServer
	projectDir string
	catalogDir string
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

func (s previewServer) PreviewAdd(_ context.Context, req *rpc.PreviewAddRequest) (*rpc.PreviewAddResponse, error) {
	if req.GetPresetId() == "" {
		return nil, status.Error(codes.InvalidArgument, "preset_id is required")
	}
	paths, err := add.ComposeFilesInDirectory(s.projectDir, req.GetComposeFile(), req.GetBaseFile())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	overrides := make(map[string]any, len(req.GetParameters()))
	for name, parameter := range req.GetParameters() {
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

	plan, err := add.Run(paths, req.GetPresetId(), s.catalogDir, overrides, true)
	if err != nil {
		var failure *add.Failure
		if errors.As(err, &failure) && failure.Kind == add.PresetFailure {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}

	result := &rpc.PreviewAddResponse{Diff: plan.Diff}
	for _, file := range plan.Files {
		action := rpc.FileAction_FILE_ACTION_CREATE
		if file.Action == "update" {
			action = rpc.FileAction_FILE_ACTION_UPDATE
		}
		result.Files = append(result.Files, &rpc.FileChange{Path: file.Path, Action: action})
	}
	return result, nil
}

func main() {
	project := flag.String("project-dir", ".", "directory containing the Compose files")
	catalog := flag.String("preset-dir", "", "local preset catalog directory")
	flag.Parse()
	if flag.NArg() != 0 {
		log.Fatal("unexpected positional arguments")
	}

	projectDir, err := add.ResolveDirectory(*project)
	if err != nil {
		log.Fatal(err)
	}
	catalogDir, err := add.ResolveDirectory(*catalog)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()

	server := grpc.NewServer(grpc.MaxRecvMsgSize(256 * 1024))
	rpc.RegisterRdtPreviewServer(server, previewServer{projectDir: projectDir, catalogDir: catalogDir})
	fmt.Printf("http://%s\n", listener.Addr())
	if err := server.Serve(listener); err != nil {
		log.Fatal(err)
	}
}
