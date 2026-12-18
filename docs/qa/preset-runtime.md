# Built-in preset audit · v2.14.0

Snapshot taken on 2026-12-16 for [#243](https://github.com/Locker-Room-Tools/RDT-GO/issues/243). All 35 built-ins passed `rdt preset test`, generation, Compose config validation and CLI smoke checks. The defaults below come from the [tagged templates](https://github.com/Locker-Room-Tools/RDT-GO/tree/v2.14.0/internal/preset/builtin). Check the current catalog with `rdt preset list --details` and required inputs with `rdt compose env`.

Registry manifests and Docker Hub tag metadata advertised Linux AMD64 and ARM64 for every row except **mssql** and **oracle** (AMD64 only). This covers 33 distinct tags. The runtime sample used Docker Desktop on Linux ARM64, Engine 29.1.3 and Compose v5.0.0-desktop.1. It used temporary credentials, isolated projects, optional parameters and loopback or disabled host ports.

- **Local** means 127.0.0.1. **Any** means the host address is unspecified. A dash means no host port, required input, declared mount or Compose probe in that column. An image can supply its own healthcheck. No required input does not establish access control.
- Mounts show container paths. Anonymous image volumes are outside this audit. Core NATS adds a data volume only with JetStream enabled. The Kafka broker, Redis and Valkey assume a trusted network.
- **Tag** means a check with the default image tag, **Alt** an alternative tag, and **Static** no runtime result. The sample covered 21 default tags and three overrides. Pull limits prevented a complete run. A dagger marks a cached digest that differed from the registry snapshot. Mutable tags can change between runs.

| Preset | Image | Host → container | Required variables | Mounts | Probe | ARM64 evidence |
| --- | --- | --- | --- | --- | --- | --- |
| `apache-php` | `php:8.4-apache` | Local 80:80 | — | bind /var/www/html (ro) | — | Tag · PHP page rendered. |
| `apache-static` | `httpd:2.4-alpine` | Local 80:80 | — | bind /usr/local/apache2/htdocs (ro) | — | Tag† · Static content served. |
| `caddy` | `caddy:2.11.9-alpine` | Local 8081:80 | — | volume /data<br>volume /config<br>bind /etc/caddy/Caddyfile (ro) | Admin config | Static |
| `cassandra` | `cassandra:5` | — | — | volume /var/lib/cassandra | CQL version | Static |
| `elasticsearch` | `docker.elastic.co/elasticsearch/elasticsearch:8.19.26` | — | ELASTIC_PASSWORD | volume /usr/share/elasticsearch/data | Cluster health | Tag · Authenticated cluster health and indexed Filebeat sample. |
| `filebeat` | `docker.elastic.co/beats/filebeat:8.19.26` | — | — | volume /usr/share/filebeat/data<br>bind /usr/share/filebeat/filebeat.yml (ro)<br>bind /var/log/rdt (ro) | — | Tag · Sample event reached stdout and Elasticsearch via Logstash. |
| `grafana` | `grafana/grafana:12.4.0` | Local 3000:3000 | GRAFANA_PASSWORD<br>GRAFANA_USER | volume /var/lib/grafana<br>bind /etc/grafana/provisioning/datasources/prometheus.yaml (ro) | API health | Static |
| `influxdb` | `influxdb:2` | — | INFLUXDB_ADMIN_TOKEN<br>INFLUXDB_PASSWORD<br>INFLUXDB_USER | volume /var/lib/influxdb2<br>volume /etc/influxdb2 | Ping | Static |
| `kafka` | `apache/kafka:3.9.1` | — | — | volume /var/lib/kafka/data | Topic list | Tag · Internal listener, topic after restart, record after recreation. |
| `kafka-ui` | `ghcr.io/kafbat/kafka-ui:v1.5.1` | Local 8090:8080 | — | — | — | Tag† · Cluster API returned ONLINE with one broker. |
| `keycloak` | `quay.io/keycloak/keycloak:26.8.2` | Local 8080:8080 | KEYCLOAK_ADMIN<br>KEYCLOAK_ADMIN_PASSWORD<br>POSTGRES_DB<br>POSTGRES_PASSWORD<br>POSTGRES_USER | — | — | Static |
| `kibana` | `docker.elastic.co/kibana/kibana:8.19.26` | Local 5601:5601 | KIBANA_ENCRYPTION_KEY<br>KIBANA_SYSTEM_PASSWORD | — | — | Tag† · Status API available after provisioning kibana_system. |
| `logstash` | `docker.elastic.co/logstash/logstash:8.19.26` | — | — | volume /usr/share/logstash/data<br>bind /usr/share/logstash/pipeline/logstash.conf (ro) | Main pipeline | Tag · Main pipeline API reachable. Filebeat event indexed in Elasticsearch. |
| `mariadb` | `mariadb:11.4` | — | MARIADB_DATABASE<br>MARIADB_PASSWORD<br>MARIADB_ROOT_PASSWORD<br>MARIADB_USER | volume /var/lib/mysql | Connect + InnoDB | Tag · Application query and row after recreation. |
| `mongo-express` | `mongo-express:1` | Local 8081:8081 | MONGO_EXPRESS_PASSWORD<br>MONGO_EXPRESS_USER<br>MONGO_URL | — | — | Tag · Basic-auth HTTP with explicit db_host and alternate MongoDB image. |
| `mongodb` | `mongo:8.0` | — | MONGO_PASSWORD<br>MONGO_USER | volume /data/db | Ping | Alt `mongo:8` · Used as the backend for Mongo Express. No independent write test. |
| `mssql` | `mcr.microsoft.com/mssql/server:2022-latest` | — | MSSQL_ACCEPT_EULA<br>MSSQL_SA_PASSWORD | volume /var/opt/mssql | SQL query | Static |
| `mysql` | `mysql:8.4` | — | MYSQL_DATABASE<br>MYSQL_PASSWORD<br>MYSQL_ROOT_PASSWORD<br>MYSQL_USER | volume /var/lib/mysql | App SQL query | Static |
| `nats` | `nats:2.15-alpine` | — | — | bind /etc/nats/nats-server.conf (ro) | Health endpoint | Tag · JetStream message after restart. Core request/reply blocked by MySQL pull. |
| `nginx-proxy` | `nginx:stable-alpine` | Any 80:80 | — | bind /etc/nginx/nginx.conf (ro) | — | Tag† · Internal HTTP and local HTTP to nginx-static via loopback override. Default mapping checked offline. |
| `nginx-spa` | `nginx:stable-alpine` | Local 80:80 | — | bind /usr/share/nginx/html (ro)<br>bind /etc/nginx/conf.d/default.conf (ro) | — | Tag† · Deep link returned the SPA through Traefik. |
| `nginx-static` | `nginx:stable-alpine` | Local 80:80 | — | bind /usr/share/nginx/html (ro)<br>bind /etc/nginx/conf.d/default.conf (ro) | — | Tag† · Index and missing-path response. Also tested as proxy upstream. |
| `opensearch` | `opensearchproject/opensearch:2.19.5` | — | OPENSEARCH_PASSWORD | volume /usr/share/opensearch/data | Cluster health | Tag† · Authenticated HTTPS cluster health reached at least yellow. |
| `oracle` | `gvenzl/oracle-xe:21-slim` | — | ORACLE_PASSWORD | volume /opt/oracle/oradata | Image script | Static |
| `pgadmin` | `dpage/pgadmin4:9` | Local 5050:80 | PGADMIN_EMAIL<br>PGADMIN_PASSWORD | volume /var/lib/pgadmin | — | Tag† · Ping returned PING. No database login tested. |
| `phpmyadmin` | `phpmyadmin:5` | Local 5051:80 | — | — | — | Tag · Login page rendered with MariaDB configured. No login tested. |
| `postgres` | `postgres:16-alpine` | Local 5432:5432 | POSTGRES_DB<br>POSTGRES_PASSWORD<br>POSTGRES_USER | volume /var/lib/postgresql/data | pg_isready | Tag · SELECT 1 and row after recreation. |
| `prometheus` | `prom/prometheus:v3.16.0` | Local 9090:9090 | — | volume /prometheus<br>bind /etc/prometheus/prometheus.yml (ro) | Readiness endpoint | Static |
| `rabbitmq` | `rabbitmq:4-alpine` | — | RABBITMQ_PASSWORD<br>RABBITMQ_USER | volume /var/lib/rabbitmq<br>bind /etc/rabbitmq/conf.d/99-rdt.conf (ro) | Port connectivity | Alt `rabbitmq:4-management-alpine` · Loopback restriction and RPC using a definitions file. |
| `redis` | `redis:8-alpine` | — | — | volume /data | Ping | Tag · Append-only configuration, key after restart and recreation. |
| `seq` | `datalust/seq:2025.2` | Local 5341:80 | SEQ_ACCEPT_EULA<br>SEQ_ADMIN_PASSWORD | volume /data | — | Static |
| `traefik` | `traefik:v3.8.0` | Local 80:80 | — | bind /etc/traefik/routes.yaml (ro) | — | Tag · Deep link routed to nginx-spa. |
| `valkey` | `valkey/valkey:8-alpine` | — | — | volume /data | PONG | Tag · Key after restart and recreation. |
| `wiremock` | `wiremock/wiremock:3.13.2` | — | — | bind /home/wiremock/mappings/hello.json (ro) | — | Alt `wiremock/wiremock:3.13.1` · GET /hello via nginx-proxy. Caddy route still pending. |
| `zookeeper` | `zookeeper:3.9` | — | — | volume /data<br>volume /datalog | Server status | Static |

## Decisions and follow-up

- Keep the 2.x proxy mapping for LAN compatibility. Warn when the built-in publishes a port. A future major version can require an explicit public binding. See the [loopback instructions](../guide/presets.md#common-presets).
- The original Go integration tests referenced 17 built-ins. Redis, Valkey, Kafka and JetStream used restarts, which can retain data in the container layer. Check changed IDs and values after recreation. The baseline separately verified five stores with retained volumes.
- Run the [scheduled checks](../development.md#docker-runtime-checks) separately from the PR smoke test. An HTTP page alone does not establish a successful admin login or database query. The scheduled selection excludes license-gated images and does not certify every catalog entry or architecture.

## Linux AMD64 follow-up · 2026-12-19

Both jobs passed in the [verification run](https://github.com/Locker-Room-Tools/RDT-GO/actions/runs/50405646715) on Ubuntu 24.04 with the default image tags. The two jobs exercised 22 distinct built-ins. The table above preserves the earlier ARM64 results.

- Integration covered all 17 built-ins from the original suite, including MySQL, Caddy, WireMock, RabbitMQ and Prometheus. After recreation, six services returned their stored data under new container IDs, including JetStream.
- Connectivity verified one online Kafka broker and a topic listing through Kafka UI, a unique Filebeat event indexed through Logstash in Elasticsearch, and an available Kibana instance.
