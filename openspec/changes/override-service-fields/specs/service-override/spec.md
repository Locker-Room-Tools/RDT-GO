## ADDED Requirements

### Requirement: Override explicit service fields

RDT SHALL accept an existing base service and generate an override for the selected image or removal of published ports. It SHALL preserve the base and unrelated override content.

#### Scenario: Change the image and remove published ports

- **WHEN** an operator requests a new image and clears the ports of an existing service
- **THEN** Docker Compose resolves to the requested image and no published ports after applying the generated override

#### Scenario: Preserve an authored field

- **WHEN** the target override already defines a field requested by the command
- **THEN** RDT reports the conflict and preserves the existing files

#### Scenario: Preview service changes

- **WHEN** the operator uses dry-run
- **THEN** RDT shows how the override would change without writing project files
