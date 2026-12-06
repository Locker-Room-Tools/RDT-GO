## ADDED Requirements

### Requirement: Common service presets

RDT SHALL ship v1 presets for Caddy, MySQL, WireMock and NATS. Each preset SHALL support a compatible image override and keep automatic host publication local unless a public Caddy domain is explicitly configured.

#### Scenario: Serve a mocked HTTP response

- **WHEN** Caddy proxies a request to the generated WireMock service
- **THEN** the client receives the response from the generated WireMock stub

#### Scenario: Run a MySQL query

- **WHEN** the generated MySQL service starts with explicit application credentials
- **THEN** the application user can query the configured database over TCP

#### Scenario: Use Core NATS and persistent JetStream

- **WHEN** Core NATS is running and a separate run enables JetStream
- **THEN** Core request/reply works and a JetStream message survives a broker restart on the named volume
