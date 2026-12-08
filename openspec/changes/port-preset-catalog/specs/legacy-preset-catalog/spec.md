## ADDED Requirements

### Requirement: Availability of the original preset catalog

The embedded Go catalog SHALL resolve these IDs from RDT 2.1.1: nginx-proxy, nginx-static, nginx-spa, apache-static, apache-php, traefik, postgres, mysql, mariadb, mssql, oracle, mongodb, redis, valkey, cassandra, influxdb, elasticsearch, opensearch, logstash, filebeat, kibana, kafka, rabbitmq, keycloak, prometheus, grafana, zookeeper, pgadmin, phpmyadmin, kafka-ui, mongo-express and seq.

#### Scenario: Generate a service using a migrated ID

- **WHEN** a user runs `rdt add` with a migrated preset ID and its required parameters
- **THEN** RDT resolves the embedded preset and generates its Compose service and declared files without invoking an external command

### Requirement: Use generated configuration paths for mounts

The catalog SHALL mount the generated path or its parent where the service consumes a generated artifact.

#### Scenario: Set a custom site directory

- **WHEN** the user adds a web preset with a custom site directory
- **THEN** the generated Compose mounts the directory containing the rendered site

### Requirement: Credentials and local access

New presets SHALL reference credentials through Compose interpolation. New default host publications SHALL bind to loopback.

#### Scenario: Render a database on the default network

- **WHEN** a user adds MariaDB with default parameters
- **THEN** the service keeps its port on the project network, uses a named data volume and requires external credentials at Compose configuration time
