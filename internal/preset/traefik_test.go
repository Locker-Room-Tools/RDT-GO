package preset

import (
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type traefikCompose struct {
	Services map[string]struct {
		Ports   []string
		Command []string
		Volumes []yaml.Node
	}
	Volumes map[string]any
}

type traefikRouter struct {
	Rule        string
	EntryPoints []string `yaml:"entryPoints"`
	Service     string
	Middlewares []string
	TLS         map[string]string
}

type traefikRoutes struct {
	HTTP struct {
		Routers     map[string]traefikRouter
		Middlewares map[string]struct {
			BasicAuth struct {
				UsersFile string `yaml:"usersFile"`
			} `yaml:"basicAuth"`
		}
	}
}

func renderTraefik(t *testing.T, options map[string]any) (traefikCompose, traefikRoutes) {
	t.Helper()
	result, err := Render("traefik", "", options)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Files) != 1 {
		t.Fatalf("expected a single generated routes file, got %v", result.Files)
	}
	var compose traefikCompose
	if err := yaml.Unmarshal(result.Compose, &compose); err != nil {
		t.Fatal(err)
	}
	var routes traefikRoutes
	if err := yaml.Unmarshal(result.Files[0].Data, &routes); err != nil {
		t.Fatal(err)
	}
	return compose, routes
}

func TestTraefikHTTPDefaults(t *testing.T) {
	compose, routes := renderTraefik(t, nil)
	service := compose.Services["traefik"]
	if !slices.Equal(service.Command, []string{
		"--entrypoints.web.address=:80",
		"--providers.file.filename=/etc/traefik/routes.yaml",
	}) || !slices.Equal(service.Ports, []string{"127.0.0.1:80:80"}) ||
		len(service.Volumes) != 1 || len(compose.Volumes) != 0 {
		t.Fatalf("unexpected default Compose service: %+v", service)
	}
	app := routes.HTTP.Routers["app"]
	if app.Rule != "PathPrefix(`/`)" || !slices.Equal(app.EntryPoints, []string{"web"}) ||
		app.TLS != nil || len(routes.HTTP.Routers) != 1 || len(routes.HTTP.Middlewares) != 0 {
		t.Fatalf("unexpected default routes: %+v", routes.HTTP)
	}
}

func TestTraefikHTTPSWithoutACME(t *testing.T) {
	compose, routes := renderTraefik(t, map[string]any{"https": true, "host": "app.example.test"})
	service := compose.Services["traefik"]
	if !slices.Equal(service.Ports, []string{"127.0.0.1:80:80", "127.0.0.1:443:443"}) ||
		!slices.Contains(service.Command, "--entrypoints.websecure.address=:443") ||
		len(service.Volumes) != 1 || len(compose.Volumes) != 0 {
		t.Fatalf("unexpected HTTPS Compose service: %+v", service)
	}
	web, secure := routes.HTTP.Routers["app"], routes.HTTP.Routers["app-https"]
	if web.Rule != "Host(\"app.example.test\")" || secure.Rule != web.Rule ||
		!slices.Equal(web.EntryPoints, []string{"web"}) || !slices.Equal(secure.EntryPoints, []string{"websecure"}) ||
		web.TLS != nil || secure.TLS == nil || len(secure.TLS) != 0 {
		t.Fatalf("unexpected HTTP and HTTPS routes: %+v", routes.HTTP.Routers)
	}
}

func TestTraefikOptionalACMERedirectAndDashboard(t *testing.T) {
	compose, routes := renderTraefik(t, map[string]any{
		"https": true, "host": "app.example.test", "dashboard_host": "ops.example.test",
		"acme_email": "ops@example.test", "redirect_http": true, "publish_public": true,
		"port": int64(8080), "https_port": int64(8443), "config_dir": "./edge config",
	})
	service := compose.Services["traefik"]
	if !slices.Equal(service.Ports, []string{"8080:80", "8443:443"}) {
		t.Errorf("unexpected published ports: %v", service.Ports)
	}
	for _, flag := range []string{
		"--entrypoints.web.http.redirections.entrypoint.to=:8443",
		"--entrypoints.web.http.redirections.entrypoint.scheme=https",
		"--certificatesresolvers.letsencrypt.acme.email=ops@example.test",
		"--certificatesresolvers.letsencrypt.acme.storage=/var/lib/traefik/acme.json",
		"--certificatesresolvers.letsencrypt.acme.httpchallenge.entrypoint=web",
		"--api.dashboard=true",
	} {
		if !slices.Contains(service.Command, flag) {
			t.Errorf("missing argument %s in %v", flag, service.Command)
		}
	}
	if slices.ContainsFunc(service.Command, func(flag string) bool { return strings.HasPrefix(flag, "--api.insecure") }) {
		t.Errorf("dashboard enabled insecure mode: %v", service.Command)
	}
	if _, ok := compose.Volumes["traefik-acme"]; !ok || len(service.Volumes) != 3 ||
		service.Volumes[2].Value != "traefik-acme:/var/lib/traefik" {
		t.Fatalf("expected dedicated ACME storage, got %+v and %v", service.Volumes, compose.Volumes)
	}

	for i, filename := range []string{"routes.yaml", "dashboard-users"} {
		var mount struct {
			Type, Source, Target string
			ReadOnly             bool `yaml:"read_only"`
			Bind                 struct {
				CreateHostPath *bool `yaml:"create_host_path"`
			}
		}
		if err := service.Volumes[i].Decode(&mount); err != nil {
			t.Fatal(err)
		}
		if mount.Type != "bind" || mount.Source != "./edge config/"+filename || mount.Target != "/etc/traefik/"+filename ||
			!mount.ReadOnly || mount.Bind.CreateHostPath == nil || *mount.Bind.CreateHostPath {
			t.Errorf("unexpected mount: %+v", mount)
		}
	}

	dashboard := routes.HTTP.Routers["dashboard"]
	wantRule := "Host(\"ops.example.test\") && (PathPrefix(\"/api\") || PathPrefix(\"/dashboard\"))"
	if dashboard.Rule != wantRule || dashboard.Service != "api@internal" ||
		!slices.Equal(dashboard.EntryPoints, []string{"websecure"}) ||
		!slices.Equal(dashboard.Middlewares, []string{"dashboard-auth"}) ||
		dashboard.TLS["certResolver"] != "letsencrypt" || routes.HTTP.Routers["app-https"].TLS["certResolver"] != "letsencrypt" ||
		routes.HTTP.Middlewares["dashboard-auth"].BasicAuth.UsersFile != "/etc/traefik/dashboard-users" {
		t.Errorf("unexpected dashboard or ACME configuration: %+v", routes.HTTP)
	}
}

func TestTraefikRejectsConflictingOptions(t *testing.T) {
	for _, tt := range []struct {
		name      string
		options   map[string]any
		parameter string
	}{
		{"missing HTTPS host", map[string]any{"https": true}, "host"},
		{"invalid HTTP host", map[string]any{"host": "two names"}, "host"},
		{"invalid dashboard host", map[string]any{"https": true, "host": "app.example.test", "dashboard_host": "two names"}, "dashboard_host"},
		{"dashboard over HTTP", map[string]any{"dashboard_host": "ops.example.test"}, "dashboard_host"},
		{"ACME without HTTPS", map[string]any{"acme_email": "ops@example.test"}, "acme_email"},
		{"redirect without HTTPS", map[string]any{"redirect_http": true}, "redirect_http"},
		{"overlapping published ports", map[string]any{"https": true, "host": "app.example.test", "https_port": int64(80)}, "https_port"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Render("traefik", "", tt.options)
			if err == nil || !strings.Contains(err.Error(), "parameter \""+tt.parameter+"\"") {
				t.Fatalf("expected validation error for %q, got %v", tt.parameter, err)
			}
		})
	}
}
