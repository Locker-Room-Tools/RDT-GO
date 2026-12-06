## Why

Preset authors need to catch invalid service inputs before creating files and find the location of broken template expressions.

## What Changes

- Allow optional inclusive integer bounds in preset manifests. Use them for published ports in the reference presets.
- Identify the template source and line in rendering errors while keeping parameter values and template expressions private.

## Capabilities

### New Capabilities

- `preset-validation`: Validate integer bounds and provide safe template diagnostics.

### Modified Capabilities

None.

## Impact

Older manifests without bounds keep their existing behavior. The built-in Postgres and Nginx presets and the local web example reject published ports outside 1–65535 before writing. The CLI continues to run independently of Docker.
