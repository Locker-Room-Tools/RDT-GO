## ADDED Requirements

### Requirement: Loopback gRPC preview service

RDT SHALL expose a separate loopback gRPC executable implementing the v1 Protobuf contract for preset discovery, validation and Compose previews. Parameter values SHALL use a string, boolean or signed 64-bit integer oneof. The preset manifest SHALL determine the accepted parameter keys, types and bounds.

#### Scenario: An existing .NET application previews a local preset

- **WHEN** a client generated from the v1 Protobuf contract describes and previews a local preset
- **THEN** the client receives manifest metadata and a redacted plan through typed responses
- **AND** the project files remain unchanged

#### Scenario: A client supplies a value that does not match the manifest

- **WHEN** a client submits an override with the wrong type or an out-of-range value
- **THEN** the service returns a gRPC invalid-argument error without exposing the supplied value
