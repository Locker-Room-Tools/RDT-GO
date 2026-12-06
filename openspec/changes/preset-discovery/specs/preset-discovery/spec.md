## ADDED Requirements

### Requirement: List a preset catalog

The CLI SHALL print one preset ID per line in alphabetical order from the selected catalog. It SHALL use the embedded catalog when no directory is supplied.

#### Scenario: Discover a local preset

- **WHEN** a user runs `rdt preset list --preset-dir ./presets` after adding a directory with a valid preset ID and a regular `preset.yaml`
- **THEN** the CLI prints the new preset ID without requiring registry changes

### Requirement: Inspect preset parameters

The CLI SHALL show parameters sorted by name with their types, whether a value must be provided, declared defaults, and applicable integer bounds. It SHALL redact secret defaults and omit their bounds.

#### Scenario: Inspect a preset with a required parameter

- **WHEN** a user runs `rdt preset show` for a preset with a required parameter and no default
- **THEN** the CLI reports the parameter as required without prompting for a value, rendering the template or changing files

#### Scenario: Inspect a secret parameter with a default

- **WHEN** a user runs `rdt preset show` for a preset that declares a secret default
- **THEN** the CLI reports that the default is redacted without disclosing its value
