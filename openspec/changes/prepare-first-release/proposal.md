## Why

The first Go release needs standalone, identifiable binaries and verified archives for the supported platforms.

## What Changes

- Add `--version` to the CLI and adapter binaries.
- Build release archives with a local packaging script.
- Include checksums, release notes, the Protobuf contract and third-party notices.

## Capabilities

### New Capabilities

- `release-archives`: Prepare and verify versioned Go release packages.

### Modified Capabilities

None.

## Impact

Maintainers can build release assets from a checked-out revision. The script writes local archives.
