## ADDED Requirements

### Requirement: Optional stdio adapter

RDT SHALL provide a separately built MCP executable that a client launches over stdio. The ordinary CLI SHALL remain independent of the MCP SDK.

#### Scenario: An MCP client starts the executable

- **WHEN** a client starts `rdt-mcp` and initializes an MCP session
- **THEN** the client can discover tools for listing presets, showing their parameters, validating overrides and previewing additions

### Requirement: Shared validation and preview

MCP tools SHALL use the existing manifest validation, renderer and Compose planner. The tool results SHALL omit secret defaults and redact preview content under the same rules as CLI dry-run.

#### Scenario: A client previews a local preset

- **WHEN** a client supplies a valid typed override object for a preset in the configured catalog
- **THEN** the tool returns a planned diff and file list without writing Compose files or artifacts

#### Scenario: A client previews a Compose override

- **WHEN** a client supplies the base and override file names in the configured project directory
- **THEN** the preview checks the base and lists changes to the override and its generated artifacts

#### Scenario: A client requests a Compose file outside the project

- **WHEN** a preview refers to a parent path or an out-of-project symlink
- **THEN** the tool rejects the request without rendering a diff of the external file
