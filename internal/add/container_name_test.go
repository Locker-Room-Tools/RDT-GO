package add

import (
	"strings"
	"testing"
)

func TestContainerNameReplacesPresetValue(t *testing.T) {
	const fragment = `services:
  app:
    image: nginx
    container_name: custom-default
`
	result, err := setPresetServiceFields([]byte(fragment), []serviceField{{"container_name", yamlString("explicit-name")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(result); strings.Count(got, "container_name:") != 1 ||
		!strings.Contains(got, "container_name: explicit-name") || !strings.Contains(got, "image: nginx") {
		t.Fatalf("unexpected fragment:\n%s", got)
	}
}
