package preset

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"unicode/utf8"
)

const MaxJSONParamsBytes = 64 * 1024

var (
	ErrJSONParamsSize      = errors.New("preset parameters exceed 64 KiB")
	ErrJSONParamsObject    = errors.New("preset parameters must contain exactly one UTF-8 JSON object")
	ErrJSONParamsDuplicate = errors.New("JSON contains a duplicate parameter name")
)

// ParseJSONParams decodes typed overrides without including supplied names or values in diagnostics.
func ParseJSONParams(data []byte) (map[string]any, error) {
	if len(data) > MaxJSONParamsBytes {
		return nil, ErrJSONParamsSize
	}

	if !utf8.Valid(data) {
		return nil, ErrJSONParamsObject
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, ErrJSONParamsObject
	}

	params := make(map[string]any)
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, ErrJSONParamsObject
		}
		name := key.(string) // A JSON object key is always a string.
		if _, exists := params[name]; exists {
			return nil, ErrJSONParamsDuplicate
		}

		value, err := decoder.Token()
		if err != nil {
			return nil, ErrJSONParamsObject
		}
		switch value := value.(type) {
		case string, bool:
			params[name] = value
		case json.Number:
			n, err := strconv.ParseInt(string(value), 10, 64)
			if err != nil {
				return nil, errors.New("JSON parameter numbers must be signed 64-bit integers without fractions or exponents")
			}
			params[name] = n
		default:
			return nil, errors.New("JSON parameter values must be strings, booleans, or integers")
		}
	}

	token, err = decoder.Token()
	if err != nil || token != json.Delim('}') {
		return nil, ErrJSONParamsObject
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, ErrJSONParamsObject
	}
	return params, nil
}
