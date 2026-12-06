## ADDED Requirements

### Requirement: Versioned JSON responses

With the global `--json` flag, RDT SHALL write one JSON response with `schema_version` and `ok` to stdout. Successful commands SHALL include a result. Failed commands SHALL include an error code and message. The CLI SHALL exit with status 0 on success, 2 for invalid arguments and 1 for other errors in JSON mode.

#### Scenario: List presets for a script

- **WHEN** a caller runs `rdt --json preset list`
- **THEN** the CLI returns the alphabetically sorted preset IDs in `result.presets`

#### Scenario: Reject invalid arguments

- **WHEN** a caller requests JSON output and supplies an invalid flag
- **THEN** stdout contains an `invalid_arguments` response, stderr is empty and the process exits with status 2

### Requirement: Machine-readable project changes

JSON mutations SHALL report the project directory and affected file paths and actions. Dry runs SHALL report `planned` and include the redacted diff. Committed operations SHALL report `applied`.

#### Scenario: Preview a project change

- **WHEN** a caller requests JSON output and a dry run for a command that changes Compose
- **THEN** the response lists the planned files and redacted diff and the project files remain unchanged

#### Scenario: A cleanup error follows a commit

- **WHEN** Compose has been committed and the transaction cannot remove its lock
- **THEN** the response includes `apply_error` and an applied result

### Requirement: Secret-safe output

JSON output SHALL omit secret defaults and use the existing redaction rules for diff content and diagnostics.

#### Scenario: Inspect a secret parameter

- **WHEN** a caller shows a preset with a secret parameter that declares a default
- **THEN** the parameter is marked secret and as having a default, with the default value omitted
