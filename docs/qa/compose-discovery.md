# Compose discovery runtime checks

Run on 2026-12-11 with Compose v5.0.0-desktop.1 and Docker Engine 29.1.3, linux/arm64 containers. The interactive tests in `cmd/rdt/compose_interactive_test.go` exercise selection and preview. The runtime checks below supplied the selected values to the same preset renderer in isolated Compose projects. All credentials were disposable and supplied separately.

| Service | Fixture and check | Result |
| --- | --- | --- |
| pgAdmin | `dpage/pgadmin4:9` with `db_host=ledger` on a fresh volume. Read `SELECT name,host,port FROM server` from the pgAdmin database. | One imported server, `ledger`, `ledger`, 5432. Registration was verified without a live PostgreSQL login. |
| phpMyAdmin | `phpmyadmin:5` with a renamed MariaDB service on a declared bridge. | [TCP connection and persisted record](python-migration.md). MySQL mapping uses the same port and is checked in the effective model tests. |
| Mongo Express | `mongo-express:1` with `db_host=store`, MongoDB `mongo:8`, matching URI-safe user and password, and `authSource=admin`. | Authenticated HTTP request to the container on 8081 returned 200 with the admin database visible. |
| Kafka UI | `ghcr.io/kafbat/kafka-ui:v1.5.1` with `bootstrap_servers=events:29092`. Apache Kafka 3.9.1 advertised `INTERNAL://events:29092,EXTERNAL://localhost:39182` with 39182 published to 9094 and controller on 9093. | `GET /api/clusters` returned status ONLINE, one broker, KRaft and read-only access. |
| Kibana | Kibana and Elasticsearch 8.19.26 with `elasticsearch_url=http://elasticsearch:9200`. Set the password of the built-in `kibana_system` account before startup. | The Kibana log confirmed Elasticsearch connectivity and `GET /api/status` reported available. |

## Event delivery

Create a separate project for each route. Supply the credentials described in the [preset guide](../guide/presets.md). The checks used the isolated clusters' elastic and admin accounts. Limit actual ingestion accounts to the necessary permissions.

```sh
rdt add elasticsearch --set publish=false
rdt add logstash --set elasticsearch_url=http://elasticsearch:9200
rdt add filebeat --set logstash_address=logstash:5044
docker compose up -d --wait
docker compose exec -T elasticsearch sh -c 'curl -s -u "elastic:$ELASTIC_PASSWORD" "localhost:9200/_search?q=message:RDT&filter_path=hits.total,hits.hits._source.message"'
```

Filebeat, Logstash and Elasticsearch 8.19.26 delivered one matching bundled example event.

```sh
rdt add opensearch
rdt add logstash --set opensearch_url=https://opensearch:9200 --set opensearch_demo_tls=true
rdt add filebeat --set logstash_address=logstash:5044
docker compose up -d --wait
printf '%s\n' 'RDT open search verification through Filebeat to Logstash pipeline test new event 150' >> filebeat/logs/example.log
docker compose exec -T opensearch sh -c 'curl -ksu "admin:$OPENSEARCH_INITIAL_ADMIN_PASSWORD" "https://localhost:9200/rdt-*/_search?filter_path=hits.total,hits.hits._source.message"'
```

OpenSearch 2.19.5 indexed the bundled example and the appended event. The route used Filebeat 8.19.26, the OpenSearch project Logstash OSS 8.9.0 image and output plugin 2.0.1. The demo cluster used self-signed certificates. The certificate verification opt-out is specific to this isolated test. Wait for indexing before evaluating search results. The pipeline can be healthy while waiting for the destination.
