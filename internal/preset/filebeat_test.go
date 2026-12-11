package preset

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestFilebeatInputAndKibanaOptionsPreserveOutput(t *testing.T) {
	tests := []struct {
		name      string
		overrides map[string]any
		output    string
	}{
		{"console", nil, "output.console"},
		{"logstash", map[string]any{"logstash_address": "logstash:5044"}, "output.logstash"},
		{"elasticsearch", map[string]any{"elasticsearch_url": "http://elasticsearch:9200"}, "output.elasticsearch"},
		{"logstash precedence", map[string]any{
			"logstash_address": "logstash:5044", "elasticsearch_url": "http://elasticsearch:9200",
		}, "output.logstash"},
	}
	type config struct {
		Inputs []struct {
			Paths []string
		} `yaml:"filebeat.inputs"`
		Kibana *struct {
			Host string
		} `yaml:"setup.kibana"`
		Settings map[string]any `yaml:",inline"`
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			render := func(overrides map[string]any) (Result, config) {
				t.Helper()
				result, err := Render("filebeat", "", overrides)
				if err != nil {
					t.Fatal(err)
				}
				if len(result.Files) != 2 || result.Files[0].Path != "filebeat/filebeat.yml" {
					t.Fatalf("unexpected generated files: %v", result.Files)
				}
				var settings config
				if err := yaml.Unmarshal(result.Files[0].Data, &settings); err != nil {
					t.Fatal(err)
				}
				return result, settings
			}

			baseResult, base := render(tt.overrides)
			if base.Kibana != nil || len(base.Inputs) != 1 || !slices.Equal(base.Inputs[0].Paths, []string{"/var/log/rdt/*.log"}) {
				t.Fatalf("unexpected default Filebeat configuration: %+v", base)
			}
			const glob = "/var/log/rdt/app logs/*[0-9].json"
			const kibana = "https://kibana.example.test:5601/proxy/kibana"
			options := map[string]any{"input_glob": glob, "kibana_host": kibana}
			maps.Copy(options, tt.overrides)
			result, custom := render(options)
			if custom.Kibana == nil || custom.Kibana.Host != kibana ||
				len(custom.Inputs) != 1 || !slices.Equal(custom.Inputs[0].Paths, []string{glob}) {
				t.Fatalf("unexpected configured input or Kibana endpoint: %+v", custom)
			}
			if !reflect.DeepEqual(base.Settings, custom.Settings) || string(result.Compose) != string(baseResult.Compose) {
				t.Fatalf("input and Kibana settings changed the output or Compose configuration: %+v", custom.Settings)
			}
			for _, output := range []string{"output.console", "output.logstash", "output.elasticsearch"} {
				if _, exists := custom.Settings[output]; exists != (output == tt.output) {
					t.Errorf("unexpected output selection: %q present = %t", output, exists)
				}
			}
		})
	}
}

func TestFilebeatRejectsEmptyInputGlob(t *testing.T) {
	_, err := Render("filebeat", "", map[string]any{"input_glob": ""})
	if err == nil || !strings.Contains(err.Error(), "parameter \"input_glob\"") {
		t.Fatalf("expected an input_glob validation error, got %v", err)
	}
}
