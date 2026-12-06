## Decisions

1. Accept `--json` before the command so even argument errors use the selected output format. Emit a single versioned response to stdout without duplicating command failures on stderr.
2. Keep argument parsing and JSON serialization in the CLI. Core mutations return the affected files, a redacted diff for previews, and whether the transaction committed.
3. A cleanup error after commit carries the applied result. Other write failures do not assert that project state is unchanged.
