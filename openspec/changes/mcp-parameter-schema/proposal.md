## Why

MCP Inspector flagged type arrays in the parameter schemas of `add_preview` and `preset_validate` as a portability issue.

## What Changes

- Advertise each supported parameter value type in its own `anyOf` branch.
- Verify typed parameter validation through a compiled adapter and MCP Inspector.

## Capabilities

### New Capabilities

- `mcp-parameter-schema`: Describe dynamic tool parameters with single-type schema branches.

### Modified Capabilities

None.

## Impact

The two tools accept the same parameter objects and continue to validate them against the selected preset manifest.
