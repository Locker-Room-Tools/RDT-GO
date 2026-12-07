## Why

When Docker Compose rejects a project, users need enough information to fix common configuration errors without exposing interpolated values in logs or JSON output.

## What Changes

- Explain two recognized `depends_on` errors using fixed messages and a canonical field path.
- Preserve the generic message for unfamiliar diagnostics and the existing JSON v1 error code, shape, exit status, and failure precedence.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `compose-check`: Report safe summaries for recognized project validation errors.

## Impact

The text and JSON messages for recognized `invalid_compose` errors become more specific.
