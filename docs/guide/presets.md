---
title: Preset catalog
---

# Preset catalog

[Documentation home](../index.md)

List the available preset IDs and see which parameters a preset accepts.

```sh
rdt preset list
rdt preset show nginx-proxy
```

`list` prints one ID per line in alphabetical order. `show` reads the manifest and prints parameter types, required values, declared defaults, and integer bounds. A dash in the default column means the manifest declares no default. Secret defaults are redacted. Both commands work without a Compose project or Docker.

The CLI also lists [registered team presets](preset-authoring.md#register-a-team-catalog) under names such as `company/internal-api`.

The embedded catalog includes 35 presets.

| Category | Presets |
| --- | --- |
| Web and proxies | `nginx-proxy`, `nginx-static`, `nginx-spa`, `apache-static`, `apache-php`, `traefik`, `caddy` |
| Databases and caches | `postgres`, `mysql`, `mariadb`, `mssql`, `oracle`, `mongodb`, `redis`, `valkey`, `cassandra`, `influxdb` |
| Search and logging | `elasticsearch`, `opensearch`, `logstash`, `filebeat`, `kibana`, `seq` |
| Messaging and coordination | `kafka`, `rabbitmq`, `nats`, `zookeeper` |
| Identity and monitoring | `keycloak`, `prometheus`, `grafana` |
| Admin and testing | `pgadmin`, `phpmyadmin`, `kafka-ui`, `mongo-express`, `wiremock` |

## Common presets

Postgres references `POSTGRES_USER`, `POSTGRES_PASSWORD`, and `POSTGRES_DB`. Supply those values through the shell or your Compose environment when running Docker Compose. Nginx uses `upstream=app:8000` by default. Set `--set upstream=service:port` to target the service on your Compose network.

| Preset | Storage and access defaults |
| --- | --- |
| `postgres` | Named data volume and loopback host port. |
| `nginx-proxy` | Read-only config mount and HTTP on `80:80`. Docker binds all host interfaces by default. |
| `caddy` | Reverse proxy on loopback HTTP by default. An explicit `domain` enables public HTTP and HTTPS. |
| `mysql` | Named data volume, explicit root and application credentials, and network-only MySQL access by default. |
| `redis` | AOF on a named volume. Access stays on the Compose network unless `publish=true` is set. This config assumes a trusted network. Configure Redis ACLs for shared networks. |
| `prometheus` | Named data volume, read-only self-scrape config and loopback UI. Set `publish=false` for Compose-network-only access. |
| `rabbitmq` | Named data volume and Compose-network-only AMQP. Use `publish=true` for loopback access. |
| `nats` | Core NATS on the project network. Enable `jetstream=true` to store streams on a named volume. |
| `wiremock` | Mock HTTP server with a generated `GET /hello` stub. Accessible on the project network by default. |

Set `--set publish=false` for `postgres`, `nginx-proxy`, or `caddy` to skip host port publication and access the service from its Compose network. Caddy requires reachable host ports when using its public automatic HTTPS setup.

For local-only access to `nginx-proxy`, replace `80:80` with `127.0.0.1:8080:80` in the generated file before starting Compose. Keep only the loopback mapping. Setting `--set port=8080` alone changes the port number and leaves the host address unspecified. RDT 2.x keeps this [Docker publication behavior](https://docs.docker.com/engine/network/port-publishing/) for existing LAN workflows.

Compose requires `RABBITMQ_USER` and `RABBITMQ_PASSWORD` when starting RabbitMQ in single-user development mode. To provision multiple users and vhosts, use `--set definitions_file=./rpc-definitions.json` and supply the file before starting the service. See the [RPC permissions example](https://github.com/Locker-Room-Tools/RDT-GO/blob/main/examples/rabbitmq-rpc/README.md).

MySQL initializes `MYSQL_DATABASE` and the application account `MYSQL_USER` using distinct `MYSQL_PASSWORD` and `MYSQL_ROOT_PASSWORD` values provided through the Compose environment. Use the application account for requests from other containers. Set `publish=true` on MySQL, WireMock or NATS to publish its client port on loopback. WireMock and the generated NATS configuration assume a trusted project network. The NATS monitoring endpoint listens only on loopback inside its container.

To try the proxy and test stub together:

```sh
rdt add wiremock
rdt add caddy --set upstream=wiremock:8080
docker compose up -d --wait
curl http://127.0.0.1:8081/hello
```

Set `domain` to a public hostname to use Caddy's automatic HTTPS. Point its DNS records at the host and make TCP ports 80 and 443 reachable. Preserve the Caddy data volume across container recreation. When an editor replaces the mounted Caddyfile atomically, recreate the container to load the new inode. See [Caddy's automatic HTTPS requirements](https://caddyserver.com/docs/automatic-https) and the [official image's bind-mount notes](https://hub.docker.com/_/caddy).

## Configure a web server name

Use `server_name` with `nginx-static`, `nginx-spa`, `apache-static`, or `apache-php`. Supply a single ASCII hostname such as `site.example.test`. Use `site_dir` for the site files and `config_dir` for server configuration. Both directories are relative to the Compose project.

```sh
rdt add apache-php --set server_name=site.example.test \
  --set site_dir=./site --set config_dir=./apache-config --dry-run
```

With Nginx, the preset adds the name to the generated `default.conf`. With Apache, setting `server_name` or `config_dir` generates and mounts an additional `rdt.conf` fragment. If only `server_name` is set, the fragment goes in the `apache-static` or `apache-php` directory. Edit the fragment after applying the preset to add more Apache directives.

## Starting services from presets

These are single-node development configurations. Databases, brokers, and collectors in this section stay on the Compose network by default. Their optional host ports bind to loopback. Web services and admin UIs in this section publish on loopback by default. Use `--set publish=false` to disable publication or `--set port=...` to avoid collisions. Review authentication, transport security, storage and backups before sharing a deployment.

Pass credentials through the Compose environment. Bootstrap credentials apply to new data volumes. Supply the following variables where relevant.

| Preset | Compose environment |
| --- | --- |
| `mariadb` | `MARIADB_ROOT_PASSWORD`, `MARIADB_DATABASE`, `MARIADB_USER`, `MARIADB_PASSWORD` |
| `mssql` | `MSSQL_SA_PASSWORD`, `MSSQL_ACCEPT_EULA=Y` after reviewing the SQL Server Developer license |
| `oracle` | `ORACLE_PASSWORD`. Optionally set both `ORACLE_APP_USER` and `ORACLE_APP_PASSWORD`. |
| `mongodb` | `MONGO_USER`, `MONGO_PASSWORD`, optional `MONGO_DB` |
| `influxdb` | `INFLUXDB_USER`, `INFLUXDB_PASSWORD`, `INFLUXDB_ADMIN_TOKEN` |
| `elasticsearch`, `opensearch` | `ELASTIC_PASSWORD` and `OPENSEARCH_PASSWORD`, respectively |
| `kibana` | `KIBANA_SYSTEM_PASSWORD`, `KIBANA_ENCRYPTION_KEY` (at least 32 characters) |
| `keycloak` | `KEYCLOAK_ADMIN`, `KEYCLOAK_ADMIN_PASSWORD`, and the three `POSTGRES_*` variables listed above |
| `grafana`, `pgadmin` | `GRAFANA_USER` and `GRAFANA_PASSWORD`, or `PGADMIN_EMAIL` and `PGADMIN_PASSWORD`, respectively |
| `mongo-express` | With `db_host`, set `MONGO_USER` and `MONGO_PASSWORD` using URI-safe values. Otherwise set `MONGO_URL` (for example `mongodb://USER:URL_ENCODED_PASSWORD@mongodb:27017/?authSource=admin`), `MONGO_EXPRESS_USER`, `MONGO_EXPRESS_PASSWORD` |
| `seq` | `SEQ_ADMIN_PASSWORD`, `SEQ_ACCEPT_EULA=Y` after reviewing the Seq license |

- Static web presets generate example content in `site_dir`. `nginx-spa` falls back to `index.html`. Traefik routes to `upstream` using a generated file and runs without a Docker socket mount.
- Kafka uses KRaft standalone. Set `internal_port=29092` to move Compose-network clients to `kafka:29092`. The default internal port is 9092. Kafka UI starts read-only and defaults to `bootstrap_servers=kafka:9092`. Set `bootstrap_servers` to match a custom internal port. When `publish=true`, host clients connect at `localhost:<port>`. Port 9093 belongs to the controller and publishing also reserves port 9094 inside the container. ZooKeeper is available as a standalone service.
- Keycloak uses PostgreSQL in development mode. Start PostgreSQL first or use `db_host` and `db_port` to point it at another instance. For phpMyAdmin, `db_host` defaults to `mysql`.
- For Grafana, `prometheus_url` defaults to `http://prometheus:9090`. In the TUI and `rdt wizard grafana`, the selected Compose files can supply an editable suggestion using the Prometheus service name and its internal listen port. If several services qualify, choose one or enter a custom URL. Discovery uses only the selected files and checks whether the services share the selected network. Enter an explicit URL when a single-file target declares `include`, a service uses `extends`, an image repository requires interpolation, or a Prometheus `--web.listen-address` lacks a valid literal port. The preset default still applies when discovery completes with no candidates.
- Elasticsearch uses authenticated HTTP for the local stack. Create the [Kibana service account password](https://www.elastic.co/guide/en/elasticsearch/reference/8.19/built-in-users.html) for `kibana_system` before starting Kibana. OpenSearch uses its demo TLS certificates and may need a [host setting for memory maps](https://docs.opensearch.org/2.19/install-and-configure/install-opensearch/docker/).
- Logstash listens for Beats and writes to stdout by default. With `elasticsearch_url`, set `LOGSTASH_ELASTICSEARCH_USER` and `LOGSTASH_ELASTICSEARCH_PASSWORD` for an account authorized to write to the destination.
- Filebeat reads `*.log` from `logs_dir` and defaults to console output. Set `logstash_address=logstash:5044` or `elasticsearch_url=http://elasticsearch:9200`. Logstash takes precedence if both are set. Direct Elasticsearch output requires `FILEBEAT_ELASTICSEARCH_USER` and `FILEBEAT_ELASTICSEARCH_PASSWORD`. The generated development setup mounts its own config read-only and lets Filebeat load it with the generating user's file ownership.
- Default SQL Server and Oracle XE images target Linux x86-64. An Oracle Free image on ARM64 uses different service names and requires compatible client settings. [SQL Server container support](https://learn.microsoft.com/en-us/sql/linux/sql-server-linux-docker-container-deployment?view=sql-server-ver16), [Oracle XE image support](https://github.com/gvenzl/oci-oracle-xe#oracle-xe-on-apple-m-chips).

Use `input_glob` for one path pattern inside the Filebeat container. RDT mounts `logs_dir` at `/var/log/rdt`, so `/var/log/rdt/app/*.json` selects JSON files under the host directory's `app` subdirectory. Quote the pattern in the shell.

```sh
rdt add filebeat --set 'input_glob=/var/log/rdt/app/*.json' \
  --set kibana_host=http://kibana:5601 --dry-run
```

Set `kibana_host` to configure the Kibana endpoint used by Filebeat setup. Use `logstash_address` or `elasticsearch_url` to select the event destination. [Filebeat Kibana endpoint](https://www.elastic.co/docs/reference/beats/filebeat/setup-kibana-endpoint)

Try Traefik with the Nginx SPA in a new project.

```sh
rdt add nginx-spa --set publish=false --set site_dir=./ui/site
rdt add traefik --set upstream=nginx-spa:80 --set port=8080
docker compose up -d --wait
curl http://127.0.0.1:8080/a/client/route
```

## Serve a site over HTTPS with Traefik

Set `host` to route requests by hostname. Set `https=true` to add an HTTPS listener for that host, and `redirect_http=true` to redirect HTTP traffic to it.

```sh
rdt add nginx-spa --set publish=false --set server_name=site.example.test
rdt add traefik --set upstream=nginx-spa:80 --set host=site.example.test \
  --set https=true --set redirect_http=true --set port=8080 --set https_port=8443
docker compose up -d --wait
curl -k --resolve site.example.test:8443:127.0.0.1 https://site.example.test:8443/a/client/route
```

With HTTPS enabled, Traefik serves its generated certificate until a certificate for the hostname is available. The example uses curl's `-k` for that local certificate.

Set `acme_email` with `https=true` to obtain and renew Let's Encrypt certificates through HTTP-01. Point the domain at the deployment and make Traefik's HTTP listener reachable on public port 80. For a direct deployment, use the standard ports and `publish_public=true` to publish them on all interfaces. The `traefik-acme` volume stores certificates and account data across container restarts. [Traefik ACME setup](https://doc.traefik.io/traefik/v3.8/reference/install-configuration/tls/certificate-resolvers/acme/)

To enable the dashboard, set `dashboard_host` with `https=true` and place an htpasswd file named `dashboard-users` in `config_dir` before starting Compose. The dashboard is served at `https://<dashboard_host>/dashboard/` and both it and `/api` require Basic Auth. Use a separate hostname for the dashboard if the app uses those paths. When ACME is enabled, point the dashboard hostname at Traefik as well.

## Connect to existing services

The wizard lists internal endpoints as `@1`, `@2` and so on. Type the token to select an endpoint, type a manual value or leave the answer blank to keep the default. Grafana offers a single reachable Prometheus URL directly and uses plain numbers for multiple matches. In the TUI choose **Preview**, select the network if prompted and review the offered backends. Discovery checks the selected Compose files without importing passwords. It assumes the standard database and logging ports. Adjust custom ports manually. The noninteractive CLI requires explicit settings for custom endpoints.

- For pgAdmin use `db_host`, `db_port` and `db_user` to register a server on first startup with Compose inline configs. Enter the database password in pgAdmin. Existing pgAdmin data can retain previous registrations.
- For phpMyAdmin select MySQL or MariaDB. For Mongo Express leave `db_host` blank to supply a complete `MONGO_URL`, including percent-encoded credentials if necessary.
- Kafka UI accepts a literal internal PLAINTEXT address advertised under the Compose service key. For other listener layouts, enter the bootstrap address manually.
- Choose one output for Logstash. For OpenSearch set `opensearch_url`, `LOGSTASH_OPENSEARCH_USER` and `LOGSTASH_OPENSEARCH_PASSWORD`. With the default image setting this selects the [OpenSearch output plugin](https://docs.opensearch.org/latest/tools/logstash/ship-to-opensearch/) image 8.9.0. Custom images must include the plugin. Only for an isolated development stack with demo certificates, `--set opensearch_demo_tls=true` disables certificate verification. Keep verification enabled elsewhere.
- Send Filebeat to OpenSearch through Logstash. Direct Filebeat and Kibana suggestions use Elasticsearch. The optional Filebeat `kibana_host` is independent of the output. See the [runtime checks](../qa/compose-discovery.md).
