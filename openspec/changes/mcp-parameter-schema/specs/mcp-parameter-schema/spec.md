## ADDED Requirements

### Requirement: Portable MCP parameter schemas

MCP tools accepting preset overrides SHALL advertise a JSON object whose values allow string, boolean, or integer through separate `anyOf` branches. The selected preset manifest SHALL continue to validate the keys, types, and constraints of the supplied parameters.

#### Scenario: An MCP client inspects and calls preset validation

- **WHEN** a client discovers `preset_validate` and sends a valid typed override object
- **THEN** the tool returns a successful validation result
- **AND** an override with an invalid type returns a tool error without exposing the supplied value
