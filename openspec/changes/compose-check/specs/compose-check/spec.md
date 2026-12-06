## ADDED Requirements

### Requirement: Validate an ordered Compose project

RDT SHALL check local Compose inputs in the supplied `-f` order and forward an optional explicit `--env-file` to Docker Compose. The operation SHALL leave project files unchanged and SHALL run without starting containers.

#### Scenario: An override resolves an invalid reference

- **WHEN** a caller supplies a base file followed by an override that resolves an invalid service dependency
- **THEN** RDT validates the merged model using the supplied order

### Requirement: Classify Compose check failures

RDT SHALL distinguish an unavailable Compose CLI, a rejected model and unresolved interpolation variables. A warning about an unset variable SHALL cause a failed check even when Compose exits successfully. A variable resolved by a default SHALL remain valid.

#### Scenario: A previously generated file leaves a variable unset

- **WHEN** Compose reports that a variable is unset and exits with status zero
- **THEN** RDT reports the variable and exits with status one

### Requirement: Return a safe check result

With `--json`, RDT SHALL return validity and any missing variable names in the existing JSON envelope. The response SHALL omit the resolved Compose model, environment values and raw Compose diagnostics.

#### Scenario: A required expression contains a private message

- **WHEN** Compose reports a missing variable using an interpolated error diagnostic
- **THEN** RDT includes the variable name and omits the private diagnostic message
