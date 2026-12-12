# 0007. Keep generated Compose projects portable

**Decision for v2.5.0** · [Issue #187](https://github.com/Locker-Room-Tools/RDT-GO/issues/187)

A developer can generate a project with RDT, share the Compose file and its companion files, and continue with Docker Compose alone. The generated stack must work without the RDT executable, the source bundle or the local journal. Document required environment values and relative paths alongside presets.

Keep generation and preview available offline for built-in presets. Printing a launch command, inspecting a project on request and validating an existing Compose file can help a developer finish that workflow. Leave starting, stopping, monitoring and supervising containers to Docker.

Use local state where it provides a concrete benefit such as undo, interrupted write recovery or protection against overwriting manual changes. Offer one-off additions without a journal. Keep managed updates explicit and require evidence of ownership. A copied project remains usable even though a fresh machine cannot prove who owns its files.

See [launch commands](0003-print-compose-launch-commands.md), [read-only MCP](0004-keep-mcp-read-only.md) and [manual cleanup](0005-keep-cleanup-manual.md).
