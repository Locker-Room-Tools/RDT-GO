## Why

Users need to check the effective Compose project before starting it. Older generated files can produce missing-variable warnings while Compose reports a successful exit.

## What Changes

- Add `rdt compose check -f <base> [-f <override>]... [--env-file <file>]`.
- Report missing interpolation variables, invalid models and unavailable Compose separately in the existing CLI JSON envelope.
- Declare the three Postgres bootstrap variables as required in the built-in preset.

## Capabilities

### New Capabilities

- `compose-check`: Check the merged Compose project and report safe diagnostics.

### Modified Capabilities

None.

## Impact

Checking a project requires the Docker Compose CLI. Preset generation and validation remain independent of Docker.
