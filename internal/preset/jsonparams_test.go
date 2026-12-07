package preset

import (
	"strings"
	"testing"
)

func TestParseJSONParams(t *testing.T) {
	values, err := ParseJSONParams([]byte(`{"label":"007","port":9223372036854775807,"publish":false}`))
	if err != nil || values["label"] != "007" || values["port"] != int64(9223372036854775807) || values["publish"] != false {
		t.Fatalf("unexpected native parameters: %v, %v", values, err)
	}

	atLimit := "{}" + strings.Repeat(" ", MaxJSONParamsBytes-2)
	if _, err := ParseJSONParams([]byte(atLimit)); err != nil {
		t.Fatalf("expected a document at the size limit to pass: %v", err)
	}

	for _, test := range []struct {
		name, input, want string
	}{
		{"empty", "", "exactly one UTF-8 JSON object"},
		{"non-object", `["synthetic-secret"]`, "exactly one UTF-8 JSON object"},
		{"malformed", `{"token":"synthetic-secret"`, "exactly one UTF-8 JSON object"},
		{"extra document", `{} {"token":"synthetic-secret"}`, "exactly one UTF-8 JSON object"},
		{"duplicate", `{"synthetic-secret":0,"synthetic\u002dsecret":1}`, "duplicate parameter name"},
		{"null", `{"token":null}`, "must be strings, booleans, or integers"},
		{"array", `{"token":["synthetic-secret"]}`, "must be strings, booleans, or integers"},
		{"nested object", `{"token":{"secret":"synthetic-secret"}}`, "must be strings, booleans, or integers"},
		{"fraction", `{"port":1.5}`, "signed 64-bit integers"},
		{"exponent", `{"port":1e3}`, "signed 64-bit integers"},
		{"overflow", `{"port":9223372036854775808}`, "signed 64-bit integers"},
		{"over limit", atLimit + " ", "exceed 64 KiB"},
		{"invalid encoding", "{\"token\":\"\xff\"}", "exactly one UTF-8 JSON object"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := ParseJSONParams([]byte(test.input))
			if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "synthetic-secret") {
				t.Errorf("expected safe diagnostic %q, got %v", test.want, err)
			}
		})
	}
}
