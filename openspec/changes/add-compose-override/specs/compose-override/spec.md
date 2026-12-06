## ADDED Requirements

### Requirement: Add a service to an override

With `--base`, RDT SHALL require an existing base file and a distinct explicit override destination in the same directory. It SHALL preserve the base file and use the override as the only Compose write target.

#### Scenario: Write and apply an override

- **WHEN** a preset adds a new service and artifacts to an override
- **THEN** the base stays unchanged and the artifact paths are correct when Docker Compose loads the base and override together

#### Scenario: Reject a collision

- **WHEN** the base or override already contains a service or resource name the preset would introduce
- **THEN** RDT reports the conflict before writing the override or generated artifacts

#### Scenario: Preview an override

- **WHEN** the operator adds a preset with `--base` and `--dry-run`
- **THEN** the diff covers the override and generated artifacts without writing them or displaying secret values
