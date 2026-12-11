package add

import (
	"net"
	"strconv"
	"strings"
)

func PrometheusURLs(paths ComposeFiles) ([]string, error) {
	return Suggestions(paths, "grafana", "prometheus_url", "")
}

func prometheusPort(command any) string {
	const defaultPort = "9090"
	var args []string
	switch value := command.(type) {
	case nil:
		return defaultPort
	case string:
		// Compose interpolates string commands before splitting them into arguments.
		if strings.Contains(value, "$") {
			return ""
		}
		args = strings.Fields(value)
	case []any:
		for _, item := range value {
			arg, ok := item.(string)
			if !ok {
				return ""
			}
			args = append(args, arg)
		}
	default:
		return ""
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
		host, port, err := net.SplitHostPort(strings.Trim(value, `"'`))
		number, numberErr := strconv.ParseUint(port, 10, 16)
		if err != nil || numberErr != nil || number == 0 || (host != "" && host != "0.0.0.0" && host != "::") {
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
