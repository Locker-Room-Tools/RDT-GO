## ADDED Requirements

### Requirement: Opt-in replacement of explicit service fields

RDT SHALL allow replacement of explicitly defined image and published ports fields when the operator supplies `--replace`. RDT SHALL report a conflict for existing fields by default.

#### Scenario: Replace an explicitly defined field

- **WHEN** the operator passes `--replace` and the selected service explicitly defines a requested image or ports value
- **THEN** RDT replaces that value, adds any requested field that is absent, and preserves unrelated override content and the base file

#### Scenario: Refuse unsafe replacement

- **WHEN** a requested replacement would edit an inherited field, affect an alias, or cannot be applied safely to the YAML layout
- **THEN** RDT reports an error and preserves the existing files

#### Scenario: Preview service changes

- **WHEN** the operator includes `--dry-run` with `--replace`
- **THEN** RDT shows the planned image or port reset, redacts existing source text in the preview, and preserves the project files
