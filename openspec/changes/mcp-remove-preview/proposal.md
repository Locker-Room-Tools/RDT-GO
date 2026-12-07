## Why

MCP clients need to see the effect of deleting a Compose service entry before asking a user to apply it.

## What Changes

- Expose the existing Compose removal planner as the read-only `remove_preview` tool.
- Return the planned diff, direct dependents and whether the service remains in the supplied model.

## Capabilities

### New Capabilities

- `mcp-remove-preview`: Preview removal from a Compose file through MCP.

### Modified Capabilities

None.

## Impact

The MCP tool reuses the Compose file arguments of `add_preview` and the result of `rdt remove --dry-run`.
