package add

import (
	"errors"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

var composeServiceName = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

// ErrIncompletePrometheusDiscovery means an explicit datasource URL is needed.
var ErrIncompletePrometheusDiscovery = errors.New("incomplete Prometheus discovery")

// PrometheusURLs offers datasource URLs from the selected Compose files.
// Preview reports project errors other than incomplete discovery.
// shortcut: inspect selected YAML only, use a Compose model if full resolution is needed.
func PrometheusURLs(paths ComposeFiles) ([]string, error) {
	project, err := paths.open()
	if err != nil {
		return nil, err
	}
	defer project.root.Close()

	override, err := parseMapping(project.target.data)
	if err != nil {
		return nil, err
	}
	var base *yaml.Node
	if project.base != nil {
		base, err = parseOverrideBase(*project.base, override)
		if err != nil {
			return nil, err
		}
	} else if override != nil {
		include, err := lookup(override, "include")
		if err != nil {
			return nil, err
		}
		if include != nil {
			return nil, ErrIncompletePrometheusDiscovery
		}
	}

	services := make(map[string]prometheusService)
	for _, root := range []*yaml.Node{base, override} {
		entries, replace := composeServices(root)
		if replace {
			clear(services)
		}
		for name, service := range entries {
			if service.Kind == yaml.AliasNode {
				service = *service.Alias
			}
			if service.Tag == "!reset" {
				delete(services, name)
				continue
			}
			previous := services[name]
			if service.Tag == "!override" {
				previous = prometheusService{}
			}
			if image, _ := lookup(&service, "image"); image != nil {
				previous.image = image
			}
			if command, _ := lookup(&service, "command"); command != nil {
				previous.command = command
			}
			if extends, _ := lookup(&service, "extends"); extends != nil {
				previous.extends = extends.Tag != "!reset" && extends.Tag != "!!null"
			}
			services[name] = previous
		}
	}

	var urls []string
	for name, service := range services {
		match, known := prometheusImage(service.image)
		if service.extends || !known {
			return nil, ErrIncompletePrometheusDiscovery
		}
		if !match || !composeServiceName.MatchString(name) {
			continue
		}
		port := prometheusPort(service.command)
		if port == "" {
			return nil, ErrIncompletePrometheusDiscovery
		}
		urls = append(urls, "http://"+net.JoinHostPort(name, port))
	}
	slices.Sort(urls)
	return urls, nil
}

type prometheusService struct {
	image, command *yaml.Node
	extends        bool
}

func composeServices(root *yaml.Node) (map[string]yaml.Node, bool) {
	if root == nil {
		return nil, false
	}
	services, err := lookup(root, "services")
	if err != nil || services == nil {
		return nil, false
	}
	if services.Tag == "!reset" {
		return nil, true
	}
	var entries map[string]yaml.Node
	if err := services.Decode(&entries); err != nil {
		return nil, false
	}
	return entries, services.Tag == "!override"
}

func prometheusImage(node *yaml.Node) (match, known bool) {
	if node == nil || node.Tag == "!reset" {
		return false, true
	}
	var image string
	if node.Decode(&image) != nil {
		return false, false
	}
	image, _, _ = strings.Cut(image, "@")
	nameStart := strings.LastIndexByte(image, '/') + 1
	name, _, _ := strings.Cut(image[nameStart:], ":")
	return name == "prometheus", !strings.Contains(image[:nameStart+len(name)], "$")
}

func prometheusPort(command *yaml.Node) string {
	const defaultPort = "9090"
	if command == nil || command.Tag == "!reset" {
		return defaultPort
	}
	var args []string
	if command.Decode(&args) != nil {
		var line string
		if command.Decode(&line) != nil {
			return ""
		}
		// Compose interpolates string commands before splitting them into arguments.
		if strings.Contains(line, "$") {
			return ""
		}
		args = strings.Fields(line)
	}
	var listenPort string
	for i := 0; i < len(args); i++ {
		flag, value, assigned := strings.Cut(strings.Trim(args[i], `"'`), "=")
		if strings.Contains(flag, "$") {
			return ""
		}
		if !assigned && i+1 < len(args) && (flag == "--config.file" || flag == "--web.listen-address") {
			i++
			value = args[i]
		}
		if flag != "--web.listen-address" {
			continue
		}
		_, port, err := net.SplitHostPort(strings.Trim(value, `"'`))
		number, numberErr := strconv.ParseUint(port, 10, 16)
		if err != nil || numberErr != nil || number == 0 {
			return ""
		}
		if listenPort == "" {
			listenPort = strconv.FormatUint(number, 10)
		}
	}
	if listenPort == "" {
		return defaultPort
	}
	return listenPort
}
