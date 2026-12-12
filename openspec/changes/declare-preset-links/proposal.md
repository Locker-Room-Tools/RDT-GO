## Why

A stack author can link Kafka UI to a named broker, but `rdt preset show kafka-ui` only describes the standalone `bootstrap_servers` parameter. It does not say which reference to write or which port the UI will use. The generator, editor and exporter also maintain parts of the same decision separately.

## What Changes

- Make the 14 built-in presets that support named instances declare that support in their manifests. Describe the five existing consumer rules and their six compatible provider pairs there.
- Show the reference key, whether it is required, compatible provider IDs and the internal address rule in `rdt preset show`. Point invalid references to compatible instances already in the stack.
- Use the same declarations for v2 generation, validation, editor choices, suggestions and export checks. Preserve the existing bundle format and generated files.
- Keep this release offline. Defer named instances from external catalogs until source selection and template isolation have their own acceptance tests.

## Capabilities

### New Capabilities

- `preset-links` — Discover and resolve explicit links between named built-in presets.

### Modified Capabilities

None.

## Impact

Proposed for 2.11.0. Changes touch `internal/preset`, `internal/add`, built-in manifests, CLI and TUI presentation, preview parity tests and user documentation. No bundle migration, new command, database, network request, Docker operation or RPC schema change is required.

See the [design](design.md), [behavioral specification](specs/preset-links/spec.md) and [implementation plan](tasks.md).
