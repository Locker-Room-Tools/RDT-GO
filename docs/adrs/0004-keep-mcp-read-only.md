# 0004. Keep the MCP adapter read-only

**Accepted**

## Context

The local `rdt-mcp` server exposes preset discovery, validation, and add and remove previews through stdio. Its operator configures a project directory at launch. Tool callers select Compose files by name inside that directory. The CLI and terminal UI already apply users' changes. [Integration guide](../guide/integrations.md#use-the-mcp-adapter) · [Issue #49](https://github.com/Locker-Room-Tools/RDT-GO/issues/49)

## Decision

Keep the existing MCP tools read-only. Users can inspect a preview in their MCP client and apply the change through the CLI or terminal UI. They run Docker separately through Compose.

A dedicated apply tool could save a context switch for a repeatable workflow in an MCP client. It would also let a tool call change project files. Stdio places the process under the host's control, and MCP recommends human confirmation while leaving the interaction model up to the application. The server would need an enforceable way to learn that a user approved the particular project change. The CLI and TUI keep project writes and recovery in the same process the user operates. [MCP tools and user interaction](https://modelcontextprotocol.io/specification/2026-07-28/server/tools#user-interaction-model)

## Revisit criteria

If a concrete workflow needs in-client apply, scope a separate issue for an explicit add-only tool. Evaluation should include all of the following.

- Keep tool registration opt-in for the operator and constrain writes to the configured project directory. Verify output and base files and every generated artifact path at apply time, including symlinks.
- Show a redacted preview and require a trusted confirmation for the exact project, files, and change. Recheck the approved state before writing and require a fresh preview if the files, preset, or requested parameters changed.
- Reuse the confirmed add transaction, including its project lock and rollback. Distinguish conflicts, failures before commit, and errors after commit so clients can recover without repeating a successful write. Cover denial, stale previews, concurrent changes, and partial failures in tests.
- Keep existing discovery, validation, and preview contracts stable. Scope service removal and Docker execution as separate decisions.
