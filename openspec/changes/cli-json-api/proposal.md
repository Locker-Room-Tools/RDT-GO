## Why

Shell scripts and agent integrations need a stable CLI contract for inspecting presets, validating inputs and making Compose changes.

## What Changes

- Add a global `--json` flag to the existing CLI.
- Return a versioned response with typed results or stable error codes.
- Return project change metadata from the generation core so the CLI can format it as text or JSON.

## Capabilities

### New Capabilities

- `cli-json-api`: Machine-readable responses for preset and Compose commands.

### Modified Capabilities

None.

## Impact

JSON mode uses the existing catalog, redaction rules and project transaction. The usual text commands keep their current behavior.
