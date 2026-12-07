## ADDED Requirements

### Requirement: Read-only removal preview over MCP

The MCP adapter SHALL offer a read-only `remove_preview` tool. It SHALL use the same path restrictions as `add_preview` and the same removal result and redaction rules as `rdt remove --dry-run`.

#### Scenario: An override entry is removed while the base service stays

- **WHEN** a client previews removal of a service whose explicit override entry and base definition both exist
- **THEN** the result includes a redacted diff of the override entry and indicates that the service is still present in the supplied model
- **AND** the tool leaves the project files untouched

#### Scenario: A service is removed despite a direct dependency

- **WHEN** a client previews removal of a service referenced by another service's `depends_on` in the same file
- **THEN** the result identifies the dependent service and reports whether the service being removed is still present
