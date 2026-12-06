## Why

Users of the Python release should find the same service choices in the Go catalog.

## What Changes

- Make all 32 preset IDs from Python 2.1.1 available in the Go binary.
- Include standalone examples for presets that shipped web content or configuration.
- Generate and validate Compose for every embedded preset in the smoke test.

## Capabilities

### New Capabilities

- `legacy-preset-catalog`: Generate the services from the Python release through the embedded Go catalog.

### Modified Capabilities

None.

## Impact

The Go catalog keeps its existing presets and adds 26 directories. Docker is optional for generating the files and is used to validate Compose and exercise runtime behavior.
