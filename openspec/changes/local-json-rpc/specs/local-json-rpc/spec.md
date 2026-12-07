## ADDED Requirements

### Requirement: Versioned RPC over local HTTP

The repository SHALL provide an optional RPC executable that serves versioned JSON-RPC methods over loopback HTTP. It SHALL provide an OpenRPC contract describing their named parameters and results.

#### Scenario: An installed client validates a preset

- **WHEN** a local client calls `v1.preset.validate` with typed overrides
- **THEN** the selected manifest validates the supplied keys and values
- **AND** the response uses the original request ID and a structured result or error

#### Scenario: The caller requests a Compose preview

- **WHEN** a client previews an addition or removal using Compose files in the configured project directory
- **THEN** it receives a redacted plan and the relevant service information
- **AND** the project files remain unchanged

#### Scenario: A listener is requested on a non-loopback interface

- **WHEN** the server is started with a non-loopback address
- **THEN** startup fails without creating that listener
