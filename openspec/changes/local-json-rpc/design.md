## Context

The first consumer communicates over a local network socket. Preset fields remain dynamic because each preset manifest defines its own keys and constraints.

## Decisions

- Use JSON-RPC 2.0 over HTTP POST on loopback. Keep the listener in a separate executable.
- Version the methods with a `v1.` prefix. Publish their named arguments and result schemas in OpenRPC. Document stable RDT error categories.
- Scope Compose paths to the configured project directory and reuse the selector from the MCP adapter.
- Decode preset overrides with the shared JSON parameter parser. Reuse the read-only core paths for listing, validation, and redacted previews.
