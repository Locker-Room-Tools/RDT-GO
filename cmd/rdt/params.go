package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"unicode/utf8"
)

const maxParamsBytes = 64 * 1024

func readParams(input io.Reader) (map[string]any, error) {
	data, err := io.ReadAll(io.LimitReader(input, maxParamsBytes+1))
	if err != nil {
		return nil, invalidArguments("cannot read preset parameters from stdin")
	}
	if len(data) > maxParamsBytes {
		return nil, invalidArguments("preset parameters on stdin exceed 64 KiB")
	}

	invalidObject := invalidArguments("stdin must contain exactly one UTF-8 JSON object")
	if !utf8.Valid(data) {
		return nil, invalidObject
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, invalidObject
	}

	params := make(map[string]any)
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, invalidObject
		}
		name := key.(string) // A JSON object key is always a string.
		if _, exists := params[name]; exists {
			return nil, invalidArguments("stdin JSON contains a duplicate parameter name")
		}

		value, err := decoder.Token()
		if err != nil {
			return nil, invalidObject
		}
		switch value := value.(type) {
		case string, bool:
			params[name] = value
		case json.Number:
			n, err := strconv.ParseInt(string(value), 10, 64)
			if err != nil {
				return nil, invalidArguments("JSON parameter numbers must be signed 64-bit integers without fractions or exponents")
			}
			params[name] = n
		default:
			return nil, invalidArguments("JSON parameter values must be strings, booleans, or integers")
		}
	}

	token, err = decoder.Token()
	if err != nil || token != json.Delim('}') {
		return nil, invalidObject
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, invalidObject
	}
	return params, nil
}
