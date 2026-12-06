## ADDED Requirements

### Requirement: Redis and Prometheus configuration

RDT SHALL ship Redis and Prometheus presets with named volumes. The Prometheus preset SHALL mount its generated configuration at the computed artifact path.

#### Scenario: Start both presets

- **WHEN** a user starts Compose projects generated from the Redis and Prometheus presets
- **THEN** Redis responds to a command and Prometheus serves healthy self-scrape results

### Requirement: RabbitMQ multi-user provisioning

RDT SHALL support a startup definitions file for RabbitMQ. It SHALL keep the file read-only in the container and leave credential hashing and topology definitions to the operator.

#### Scenario: Separate RPC callers

- **WHEN** RabbitMQ starts with the RPC example and distinct credentials for its callers and worker
- **THEN** an authorized request and reply succeed and a caller cannot publish as another caller or consume another caller's replies

#### Scenario: Bootstrap without definitions

- **WHEN** startup definitions are omitted
- **THEN** the generated Compose requires explicit broker credentials
