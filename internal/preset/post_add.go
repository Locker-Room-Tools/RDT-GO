package preset

// PostAdd returns follow-up steps for the built-in preset and its validated overrides.
func (p *Loaded) PostAdd(overrides map[string]any) string {
	if !p.builtin {
		return ""
	}
	switch p.config.ID {
	case "filebeat":
		return "Review the generated filebeat.yml and put the logs you want to ship in the host directory mounted at /var/log/rdt. If using the Elasticsearch output, set FILEBEAT_ELASTICSEARCH_USER and FILEBEAT_ELASTICSEARCH_PASSWORD before starting Compose."
	case "logstash":
		return "Review the generated logstash.conf and point Beats clients on the same Compose network at logstash:5044. If using the Elasticsearch output, set LOGSTASH_ELASTICSEARCH_USER and LOGSTASH_ELASTICSEARCH_PASSWORD before starting Compose."
	case "nginx-proxy":
		const guidance = "Review the server name and upstream in the generated nginx.conf. Make sure Nginx can reach that upstream on its Compose network."
		raw, supplied := overrides["publish"]
		if publish, err := p.config.Parameters["publish"].value(raw, supplied); err == nil && publish == true {
			return guidance + "\nWarning: Docker publishes the proxy port on all host interfaces by default. For local access, bind it to 127.0.0.1 before starting Compose."
		}
		return guidance
	case "prometheus":
		return "Add your scrape targets to the generated prometheus.yml before starting Compose."
	}
	return ""
}
