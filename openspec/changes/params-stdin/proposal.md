## Why

Scripts and agent clients need to supply typed preset parameters without placing values in process arguments.

## What Changes

- Add `--params-stdin` to `rdt add` and `rdt preset validate`.
- Read one size-limited JSON object and pass native scalar values to the existing preset validation.
- Use the existing JSON response format and secret redaction.

## Capabilities

### New Capabilities

- `preset-stdin-parameters`: Accept typed overrides from standard input.

### Modified Capabilities

None.

## Impact

The new flag is an optional parameter source for existing commands and uses the current preset format.
