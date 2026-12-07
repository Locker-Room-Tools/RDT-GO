## Why

MCP clients need to discover presets, validate parameters and preview Compose updates through the same operations available in RDT.

## What Changes

- Build the optional `rdt-mcp` executable, launched directly over stdio by an MCP client.
- Offer read-only preset listing, description, validation and addition previews.
- Select the project directory and optional local catalog when launching the adapter.

## Capabilities

### New Capabilities

- `preset-mcp`: Discover, validate and preview presets from an MCP client.

### Modified Capabilities

None.

## Impact

The adapter uses the existing preset catalog, parameter parser, validator and Compose planner. The CLI keeps its current commands, JSON contract and dependency closure.
