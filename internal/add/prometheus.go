package add

import (
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

var composeServiceName = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

// PrometheusURLs offers datasource URLs from the local Compose files. The
// normal preview still validates the project and reports any Compose errors.
func PrometheusURLs(paths ComposeFiles) []string {
	project, err := paths.open()
	if err != nil {
		return nil
	}
	defer project.root.Close()

	override, err := parseMapping(project.target.data)
	if err != nil {
		return nil
	}
	var base *yaml.Node
	if project.base != nil {
		base, err = parseOverrideBase(*project.base, override)
		if err != nil {
			return nil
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
			services[name] = previous
		}
	}

	var urls []string
	for name, service := range services {
		if !composeServiceName.MatchString(name) || !isPrometheusImage(service.image) {
			continue
		}
		urls = append(urls, "http://"+net.JoinHostPort(name, prometheusPort(service.command)))
	}
	slices.Sort(urls)
	return urls
}

type prometheusService struct {
	image, command *yaml.Node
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

func isPrometheusImage(node *yaml.Node) bool {
	var image string
	if node == nil || node.Tag == "!reset" || node.Decode(&image) != nil {
		return false
	}
	image, _, _ = strings.Cut(image, "@")
	name, _, _ := strings.Cut(image[strings.LastIndexByte(image, '/')+1:], ":")
	return name == "prometheus"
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
			return defaultPort
		}
		args = strings.Fields(line)
	}
	for i, arg := range args {
		flag, address, assigned := strings.Cut(arg, "=")
		if flag != "--web.listen-address" {
			continue
		}
		if !assigned && i+1 < len(args) {
			address = args[i+1]
		}
		_, port, err := net.SplitHostPort(strings.Trim(address, `"'`))
		number, numberErr := strconv.ParseUint(port, 10, 16)
		if err == nil && numberErr == nil && number != 0 {
			return strconv.FormatUint(number, 10)
		}
	}
	return defaultPort
}
