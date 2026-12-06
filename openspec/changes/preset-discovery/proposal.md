## Why

Users need to find preset IDs and their parameters directly from the CLI.

## What Changes

- Add `rdt preset list [--preset-dir <dir>]` to enumerate a catalog.
- Add `rdt preset show <preset> [--preset-dir <dir>]` to display parameter metadata from the existing manifest.

## Capabilities

### New Capabilities

- `preset-discovery`: Browse the built-in or local catalog and inspect a preset's parameter declarations.

### Modified Capabilities

None.

## Impact

The CLI reads the existing v1 manifest format. A local preset remains discoverable when installed as a directory containing its manifest.
