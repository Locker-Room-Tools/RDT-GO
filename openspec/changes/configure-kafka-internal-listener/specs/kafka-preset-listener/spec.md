## ADDED Requirements

### Requirement: Configurable Kafka port within Compose

The Kafka preset SHALL accept an integer `internal_port` between 1 and 65535 with a default of 9092. It SHALL use that port for the internal listener, the address advertised to Compose-network clients and the broker healthcheck. The `port` and `publish` parameters SHALL retain their host publishing behavior.

#### Scenario: An existing service expects Kafka on port 29092

- **WHEN** a user adds the Kafka preset with `internal_port=29092`
- **THEN** the broker listens on port 29092 and advertises `kafka:29092` to Compose-network clients
- **AND** the broker healthcheck uses port 29092

#### Scenario: The requested port is already in use by another Kafka listener

- **WHEN** a user selects internal port 9093 or selects internal port 9094 with external publishing enabled
- **THEN** preset validation fails before any output files are written
