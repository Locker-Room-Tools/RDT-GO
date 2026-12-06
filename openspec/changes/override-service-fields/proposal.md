## Why

Operators need to prepare deployment overrides for services already present in Compose. Repeating the entire service can unintentionally replace settings or add extra published ports.

## What Changes

- Add `rdt compose override` with explicit image and remove-published-ports operations.
- Support a new override or adding new fields to an existing override, with dry-run support.
- Verify the effective image and port list using Docker Compose in the smoke test.

## Capabilities

### New Capabilities

- `service-override`: Generate a minimal Compose override for an existing service.

### Modified Capabilities

None.

## Impact

The command works with a base and override in the same project directory. Compose applies the override using its own merge rules.
