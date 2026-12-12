package preset

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"go.yaml.in/yaml/v3"
)

func TestWebPresetServerOptions(t *testing.T) {
	tests := []struct {
		id           string
		page         string
		pageTarget   string
		config       string
		configTarget string
		directive    string
	}{
		{"nginx-static", "index.html", "/usr/share/nginx/html", "default.conf", "/etc/nginx/conf.d/default.conf", "server_name site.example.test;"},
		{"nginx-spa", "index.html", "/usr/share/nginx/html", "default.conf", "/etc/nginx/conf.d/default.conf", "server_name site.example.test;"},
		{"apache-static", "index.html", "/usr/local/apache2/htdocs", "rdt.conf", "/usr/local/apache2/conf/extra/rdt.conf", "ServerName site.example.test"},
		{"apache-php", "index.php", "/var/www/html", "rdt.conf", "/etc/apache2/conf-enabled/rdt.conf", "ServerName site.example.test"},
	}
	type mount struct {
		Type     string
		Source   string
		Target   string
		ReadOnly bool `yaml:"read_only"`
		Bind     struct {
			CreateHostPath *bool `yaml:"create_host_path"`
		}
	}
	type service struct {
		Command []string
		Volumes []mount
	}
	type model struct{ Services map[string]service }
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			defaults, err := Render(tt.id, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			var original model
			if err := yaml.Unmarshal(defaults.Compose, &original); err != nil {
				t.Fatal(err)
			}
			defaultCount := 2
			if tt.config == "rdt.conf" {
				defaultCount = 1
			}
			if len(defaults.Files) != defaultCount || len(original.Services[tt.id].Volumes) != defaultCount || len(original.Services[tt.id].Command) != 0 {
				t.Fatalf("unexpected defaults: %s (%d files)", defaults.Compose, len(defaults.Files))
			}
			for _, file := range defaults.Files {
				if strings.Contains(string(file.Data), "server_name ") || strings.Contains(string(file.Data), "ServerName ") {
					t.Fatalf("default %s sets a server name:\n%s", file.Path, file.Data)
				}
			}

			result, err := Render(tt.id, "", map[string]any{
				"server_name": "site.example.test",
				"site_dir":    "./site files",
				"config_dir":  "./web config",
			})
			if err != nil {
				t.Fatal(err)
			}
			files := make(map[string]string)
			for _, file := range result.Files {
				files[file.Path] = string(file.Data)
			}
			configPath := "web config/" + tt.config
			if len(files) != 2 || files["site files/"+tt.page] == "" || !strings.Contains(files[configPath], tt.directive+"\n") {
				t.Fatalf("unexpected generated files: %v", files)
			}
			var configured model
			if err := yaml.Unmarshal(result.Compose, &configured); err != nil {
				t.Fatal(err)
			}
			web := configured.Services[tt.id]
			var command []string
			if tt.id == "apache-static" {
				command = []string{"httpd-foreground", "-c", "Include " + tt.configTarget}
			}
			if !slices.Equal(web.Command, command) {
				t.Errorf("command = %#v, want %#v", web.Command, command)
			}
			if len(web.Volumes) != 2 {
				t.Fatalf("expected site and config mounts, got %+v", web.Volumes)
			}
			for i, want := range [][2]string{{"./site files", tt.pageTarget}, {"./" + configPath, tt.configTarget}} {
				mount := web.Volumes[i]
				if mount.Type != "bind" || mount.Source != want[0] || mount.Target != want[1] ||
					!mount.ReadOnly || mount.Bind.CreateHostPath == nil || *mount.Bind.CreateHostPath {
					t.Errorf("mount %d = %+v, want read-only %q at %q", i, mount, want[0], want[1])
				}
			}

			invalid := "invalid name.example.test"
			_, err = Render(tt.id, "", map[string]any{"server_name": invalid})
			if err == nil || !strings.Contains(err.Error(), "parameter \"server_name\" must be an ASCII hostname") ||
				strings.Contains(err.Error(), invalid) {
				t.Fatalf("expected a safe hostname validation error, got %v", err)
			}
		})
	}
}

func TestApacheConfigEnabledByEitherOption(t *testing.T) {
	for _, id := range []string{"apache-static", "apache-php"} {
		t.Run(id, func(t *testing.T) {
			withName, err := Render(id, "", map[string]any{"server_name": "localhost"})
			if err != nil {
				t.Fatal(err)
			}
			if len(withName.Files) != 2 || withName.Files[0].Path != id+"/rdt.conf" ||
				!strings.Contains(string(withName.Files[0].Data), "ServerName localhost\n") {
				t.Fatalf("expected server name in the default Apache config directory, got %v", withName.Files)
			}

			withDir, err := Render(id, "", map[string]any{"config_dir": "./apache config"})
			if err != nil {
				t.Fatal(err)
			}
			if len(withDir.Files) != 2 || withDir.Files[0].Path != "apache config/rdt.conf" ||
				strings.Contains(string(withDir.Files[0].Data), "ServerName") {
				t.Fatalf("expected a configurable Apache fragment, got %v", withDir.Files)
			}
		})
	}
}

func TestFileConditionRequiresPublicBooleanOutput(t *testing.T) {
	tests := []struct {
		condition string
		want      string
	}{
		{"yes", "must render true or false"},
		{`{{ .Params.private }}`, "cannot render preset.yaml files.config.when"},
	}
	for _, tt := range tests {
		config := manifest{
			Parameters: map[string]parameter{"private": {Type: "string", Secret: true}},
			Files:      map[string]fileTemplate{"config": {When: tt.condition}},
		}
		const secret = "private-condition-value"
		_, err := render(fstest.MapFS{}, config, map[string]any{"private": secret}, "")
		if err == nil || !strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), secret) {
			t.Errorf("condition %q returned %v, want %q without the parameter value", tt.condition, err, tt.want)
		}
	}
}
