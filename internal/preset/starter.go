package preset

import (
	"errors"
	"fmt"
)

func starterSources(id, dir, kind, provider string) (string, string, error) {
	if provider != "" && kind != "consumer" {
		return "", "", errors.New("--provider requires a consumer starter")
	}
	switch kind {
	case "standalone":
		return fmt.Sprintf(starterManifest, id), fmt.Sprintf(starterCompose, id), nil
	case "provider":
		return fmt.Sprintf(starterManifest, id) + providerDeclaration, fmt.Sprintf(providerCompose, id), nil
	case "consumer":
		catalog, err := Instances(dir)
		if err != nil {
			return "", "", err
		}
		if provider == "" {
			for _, candidate := range catalog.IDs() {
				if !catalog.Lookup(candidate).HasEndpoint() {
					continue
				}
				if provider != "" {
					return "", "", errors.New("multiple providers available, select one with --provider <id>")
				}
				provider = candidate
			}
		}
		endpoint := catalog.Lookup(provider)
		if !endpoint.HasEndpoint() || provider == id {
			return "", "", errors.New("select an existing local provider with a service port")
		}
		port, err := endpoint.ServicePort(nil)
		if err != nil {
			return "", "", err
		}
		return fmt.Sprintf(consumerManifest, id, provider, provider, port), fmt.Sprintf(consumerCompose, id), nil
	default:
		return "", "", errors.New("unknown preset starter type")
	}
}

const providerDeclaration = `instance:
  storage: none
  service_port: 80
`

const providerCompose = `services:
  {{ or .Instance %q | quote }}:
    image: {{ .Params.image | quote }}
    healthcheck:
      test: ["CMD", "wget", "-q", "--spider", "http://127.0.0.1/"]
      interval: 5s
      timeout: 3s
      retries: 5
`

const consumerManifest = `format_version: 1
id: %q
compose: compose.yaml.tmpl
instance:
  storage: none
  reference:
    parameter: host
    providers: [%q]
    required: true
    value: host
    port_parameter: server_port
parameters:
  host: {type: string, default: %q}
  server_port: {type: integer, min: 1, max: 65535, default: %d}
  timeout: {type: integer, min: 1, max: 60, default: 5}
`

// Pass connection settings as arguments so the script stays constant.
const consumerCompose = `services:
  {{ or .Instance %q | quote }}:
    image: python:3.13-alpine
    command:
      - python
      - -c
      - |
        import socket
        import sys
        socket.create_connection((sys.argv[1], int(sys.argv[2])), timeout=int(sys.argv[3])).close()
      - {{ .Params.host | quote }}
      - "{{ .Params.server_port }}"
      - "{{ .Params.timeout }}"
`
