## ADDED Requirements

### Requirement: Discover named preset support

RDT SHALL derive named instance eligibility, storage policy and direct reference rules from validated built-in manifests. The human-readable `rdt preset show` output SHALL distinguish named bundle rules from standalone parameter defaults.

#### Scenario: Inspect a consumer

- **WHEN** a user inspects `kafka-ui`
- **THEN** the existing parameter table still shows the standalone default
- **AND** the named instance section identifies `references.bootstrap_servers` as required, lists `kafka` and shows that the address uses the target name and internal port

#### Scenario: Invalid declaration

- **WHEN** a declaration has unknown fields, ambiguous port sources, invalid destination types, a secret parameter, an unknown provider or a provider that itself consumes a link
- **THEN** catalog validation fails with the preset ID and offending field
- **AND** the diagnostic omits parameter values

#### Scenario: Unsupported source

- **WHEN** a named bundle selects an external catalog or a built-in lacking an instance declaration
- **THEN** generation fails before writing project files
- **AND** a local ID cannot inherit support from a matching built-in ID

### Requirement: Select an explicit provider by instance name

RDT SHALL resolve at most one outgoing reference per named consumer against all instances in the same bundle. Resolution SHALL be independent of declaration order and SHALL preserve the user's target choice.

#### Scenario: Choose among compatible databases

- **WHEN** phpMyAdmin references `reports` and the bundle also contains `orders` (MySQL) followed by `reports` (MariaDB)
- **THEN** the generated client uses `reports` on port 3306
- **AND** it depends only on `reports` with condition `service_healthy`

#### Scenario: Missing or invalid target

- **WHEN** a required reference is absent, misspelled or points to a missing or incompatible instance
- **THEN** generation fails before writes and identifies the consumer, expected key and provider IDs
- **AND** the diagnostic lists only eligible target names in stable order when candidates exist
- **AND** a sole candidate is never implicitly selected

#### Scenario: Optional link omitted

- **WHEN** pgAdmin omits `references.db_host` even though a PostgreSQL instance exists
- **THEN** the generated service has no injected dependency or preconfigured server

#### Scenario: Conflicting input

- **WHEN** a named request or its selected profile supplies a reserved destination such as `db_port`, or the request supplies an extra reference
- **THEN** RDT rejects it without disclosing the supplied value or writing project files

### Requirement: Derive internal endpoints consistently

RDT SHALL derive connection inputs from the provider instance name and its declared internal port after profile selection. Batch, managed and read-only preview paths SHALL agree on the endpoint and health dependency. Derivation SHALL leave the source requests and profiles unchanged.

#### Scenario: Internal listener differs from published port

- **WHEN** Kafka UI references `events` and the selected profile sets `internal_port: 19092` and published `port: 29092`
- **THEN** the UI receives `events:19092`
- **AND** selecting the base again yields `events:9092` with default settings

#### Scenario: Provisioned data source

- **WHEN** Grafana references a Prometheus instance named `metrics`
- **THEN** the provisioned URL is `http://metrics:9090` regardless of publishing
- **AND** the generated companion file remains scoped to the Grafana instance

#### Scenario: Resource isolation

- **WHEN** a stateless client claims storage, a persistent preset lacks its instance-scoped volume or generated resources conflict with another instance
- **THEN** the operation fails before writes even if the connection itself is valid

### Requirement: Preserve author intent across editing and export

RDT SHALL use the same compatible provider set for named editor choices, suggestions and validation. Saving and supported exports SHALL preserve explicit reference names. Export SHALL retain the full regeneration check.

#### Scenario: Edit and save

- **WHEN** the user accepts a named broker's Kafka UI suggestion and saves a copy with a selected profile
- **THEN** the copy records the broker name under `references.bootstrap_servers`
- **AND** it retains all profiles and contains no generated address override

#### Scenario: Inexact reconstruction

- **WHEN** a dependency suggests a supported link but the regenerated model differs or required companion files cannot be reconstructed
- **THEN** export refuses without emitting a partial bundle

#### Scenario: Standalone and legacy usage

- **WHEN** a standalone preset or a v1 bundle specifies a manual connection endpoint
- **THEN** existing parameter validation and rendering continue without requiring a named reference
