## ADDED Requirements

### Requirement: Remove an explicit service entry

RDT SHALL remove an explicit service entry from the selected Compose file. It SHALL preserve unrelated Compose content, including other service definitions and top-level volume declarations. It SHALL preserve environment files and companion configs.

#### Scenario: Preview a service removal

- **WHEN** a caller requests a removal in dry-run mode
- **THEN** RDT reports the planned file change and a redacted diff, leaving the project unchanged

#### Scenario: Report existing dependents

- **WHEN** a surviving service still declares a direct `depends_on` on the selected service
- **THEN** RDT reports the dependent and preserves its Compose definition

### Requirement: Report effective presence after an override edit

When given a base file, RDT SHALL report whether the selected service is still present after deleting the entry from the override. RDT SHALL preserve the base file.

#### Scenario: An override only changes a base service

- **WHEN** a caller removes an override entry for a service still defined by the base
- **THEN** RDT reports that the service is still present in the resulting model

#### Scenario: A service exists only in the override

- **WHEN** a caller removes the sole definition from the override
- **THEN** RDT reports that the service is absent from the model formed by the supplied files
