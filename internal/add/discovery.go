package add

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"rdt/internal/preset"
)

var composeServiceName = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

// ErrIncompleteDiscovery means the selected model cannot supply reliable endpoints.
var ErrIncompleteDiscovery = errors.New("incomplete service discovery")

func selectedServices(paths ComposeFiles) (map[string]any, error) {
	project, err := paths.open()
	if err != nil {
		return nil, err
	}
	defer project.root.Close()
	if project.base != nil {
		override, err := parseMapping(project.target.data)
		if err != nil {
			return nil, err
		}
		if _, err = parseOverrideBase(*project.base, override); err != nil {
			return nil, err
		}
	} else if len(project.target.data) == 0 {
		return nil, nil
	}
	data := project.target.data
	if len(data) == 0 {
		data = []byte("{}")
	}
	model, err := project.model(data)
	if err != nil || model["include"] != nil {
		return nil, ErrIncompleteDiscovery
	}
	services, _ := model["services"].(map[string]any)
	return services, nil
}

func StartupChoices(paths ComposeFiles) ([]StartupDependency, error) {
	services, err := selectedServices(paths)
	if err != nil {
		return nil, err
	}
	var choices []StartupDependency
	for name, value := range services {
		service, _ := value.(map[string]any)
		if !composeServiceName.MatchString(name) {
			continue
		}
		condition := "service_started"
		if hasStartupHealthcheck(service) {
			condition = "service_healthy"
		}
		choices = append(choices, StartupDependency{name, condition})
	}
	slices.SortFunc(choices, func(a, b StartupDependency) int { return strings.Compare(a.Service, b.Service) })
	return choices, nil
}

// Only expose literal internal endpoints. Never transfer backend credentials.
var backends = map[string]map[string]string{
	"grafana":       {"prometheus_url": "prometheus"},
	"pgadmin":       {"db_host": "postgres"},
	"phpmyadmin":    {"db_host": "mysql"},
	"mongo-express": {"db_host": "mongo"},
	"kafka-ui":      {"bootstrap_servers": "kafka"},
	"kibana":        {"elasticsearch_url": "elasticsearch"},
	"filebeat":      {"elasticsearch_url": "elasticsearch", "logstash_address": "logstash", "kibana_host": "kibana"},
	"logstash":      {"elasticsearch_url": "elasticsearch", "opensearch_url": "opensearch"},
}

func HasSuggestions(id string) bool { return backends[id] != nil }

func Suggestions(paths ComposeFiles, id, param, network string) ([]string, error) {
	kind := backends[id][param]
	if kind == "" {
		return nil, nil
	}
	services, err := selectedServices(paths)
	if err != nil {
		return nil, err
	}
	return suggestedEndpoints(services, kind, network)
}

// DatabaseAdmin identifies the built-in companion for a database preset.
func DatabaseAdmin(database string) string {
	switch database {
	case "mysql", "mariadb":
		return "phpmyadmin"
	case "postgres":
		return "pgadmin"
	case "mongodb":
		return "mongo-express"
	default:
		return ""
	}
}

// SuggestedAdmin returns a built-in wizard choice only when the newly added
// database can be discovered on the selected network. Discovery is optional.
func SuggestedAdmin(paths ComposeFiles, database, network string) string {
	admin := DatabaseAdmin(database)
	if admin == "" {
		return ""
	}
	services, err := selectedServices(paths)
	if err != nil {
		return ""
	}
	hosts, err := suggestedEndpoints(services, backends[admin]["db_host"], network)
	if err != nil || !slices.Contains(hosts, database) {
		return ""
	}
	image, _ := imageRepositoryName(preset.DescribeMetadata(admin, "").Image)
	for name, value := range services {
		service, _ := value.(map[string]any)
		ref, _ := service["image"].(string)
		repo, _ := imageRepositoryName(ref)
		if name == admin || repo == image {
			return ""
		}
	}
	return admin
}

func imageRepositoryName(image string) (string, bool) {
	repo, _, _ := strings.Cut(image, "@")
	prefix := strings.LastIndexByte(repo, '/') + 1
	repo, _, _ = strings.Cut(repo[prefix:], ":")
	return repo, !strings.Contains(image[:prefix+len(repo)], "$")
}

func suggestedEndpoints(services map[string]any, kind, network string) ([]string, error) {
	if network == "" {
		network = "default"
	}
	var results []string
	var unsupportedKafka []string
	for name, value := range services {
		service, _ := value.(map[string]any)
		image, _ := service["image"].(string)
		repo, literal := imageRepositoryName(image)
		if service["extends"] != nil || !literal {
			return nil, ErrIncompleteDiscovery
		}
		if repo != kind && !(kind == "mysql" && repo == "mariadb") {
			continue
		}
		if !composeServiceName.MatchString(name) || service["network_mode"] != nil {
			continue
		}
		networks, resolved := service["networks"].(map[string]any)
		if service["networks"] != nil && !resolved {
			return nil, ErrIncompleteDiscovery
		}
		for key := range networks {
			if strings.Contains(key, "$") {
				return nil, ErrIncompleteDiscovery
			}
		}
		_, shared := networks[network]
		if !shared && !(len(networks) == 0 && network == "default") {
			continue
		}
		endpoint := name
		switch kind {
		case "prometheus":
			port := prometheusPort(service["command"])
			if port == "" {
				return nil, ErrIncompleteDiscovery
			}
			endpoint = "http://" + net.JoinHostPort(name, port)
		case "kafka":
			env, _ := service["environment"].(map[string]any)
			endpoint = kafkaEndpoint(name, env)
			if endpoint == "" {
				unsupportedKafka = append(unsupportedKafka, name)
				continue
			}
		case "logstash":
			endpoint += ":5044"
		case "kibana":
			endpoint = "http://" + name + ":5601"
		case "elasticsearch":
			endpoint = "http://" + name + ":9200"
		case "opensearch":
			endpoint = "https://" + name + ":9200"
		}
		results = append(results, endpoint)
	}
	slices.Sort(results)
	if len(unsupportedKafka) > 0 {
		slices.Sort(unsupportedKafka)
		return results, fmt.Errorf("cannot determine a unique internal Kafka PLAINTEXT bootstrap address for %s, enter it manually", strings.Join(unsupportedKafka, ", "))
	}
	return results, nil
}

func kafkaEndpoint(name string, env map[string]any) string {
	list := func(key string) []string { return strings.Split(fmt.Sprint(env["KAFKA_"+key]), ",") }
	var result string
	for _, item := range list("ADVERTISED_LISTENERS") {
		label, address, ok := strings.Cut(item, "://")
		if label == "EXTERNAL" || slices.Contains(list("CONTROLLER_LISTENER_NAMES"), label) {
			continue
		}
		host, port, err := net.SplitHostPort(address)
		n, e := strconv.ParseUint(port, 10, 16)
		if !ok || err != nil || e != nil || n == 0 || host != name || result != "" ||
			(label != "INTERNAL" && label != "PLAINTEXT") ||
			!slices.Contains(list("LISTENERS"), label+"://:"+port) ||
			!slices.Contains(list("LISTENER_SECURITY_PROTOCOL_MAP"), label+":PLAINTEXT") {
			return ""
		}
		result = address
	}
	return result
}
