## Why

A consumer on the same machine needs a stable API to discover and validate presets and preview Compose changes.

## What Changes

- Build the optional `rdt-rpc` server with JSON-RPC 2.0 over loopback HTTP.
- Provide versioned methods for the preset catalog, validation, and add and remove previews.
- Publish a machine-readable OpenRPC contract for consumers.

## Capabilities

### New Capabilities

- `local-json-rpc`: Call read-only RDT operations through a local HTTP API.

### Modified Capabilities

None.

## Impact

The API uses the existing RDT operations and preset parameter parser. The ordinary CLI and optional MCP executable keep their existing entry points.
