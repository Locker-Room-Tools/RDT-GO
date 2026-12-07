package main

import (
	"io"

	"rdt/internal/preset"
)

func readParams(input io.Reader) (map[string]any, error) {
	data, err := io.ReadAll(io.LimitReader(input, preset.MaxJSONParamsBytes+1))
	if err != nil {
		return nil, invalidArguments("cannot read preset parameters from stdin")
	}

	params, err := preset.ParseJSONParams(data)
	switch err {
	case nil:
		return params, nil
	case preset.ErrJSONParamsSize:
		return nil, invalidArguments("preset parameters on stdin exceed 64 KiB")
	case preset.ErrJSONParamsObject:
		return nil, invalidArguments("stdin must contain exactly one UTF-8 JSON object")
	case preset.ErrJSONParamsDuplicate:
		return nil, invalidArguments("stdin JSON contains a duplicate parameter name")
	default:
		return nil, invalidArguments(err.Error())
	}
}
