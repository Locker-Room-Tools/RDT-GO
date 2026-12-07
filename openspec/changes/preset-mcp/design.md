## Context

The catalog, preset validation and add dry-run are already independent of the CLI. An MCP host can launch a separate process to call them.

## Decisions

- Use the official Go MCP SDK in `cmd/rdt-mcp`. Run the server over stdio and reserve stdout for protocol messages.
- Select the directory containing the Compose files and the optional local catalog for the process. Accept direct-child Compose names in requests and use the existing core checks for symlinks and file conflicts.
- Decode overrides with the shared bounded JSON parser. Preserve native types, exact signed 64-bit integers and duplicate-key validation.
- Return structured results with a text fallback. Reuse manifest redaction and the add dry-run diff. Preview always selects the dry-run path and exposes no apply argument.
