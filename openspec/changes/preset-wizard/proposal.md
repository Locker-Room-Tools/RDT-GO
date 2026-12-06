## Why

Users adding a service by hand need to discover preset parameters and check project changes before writing.

## What Changes

- Add `rdt wizard <preset> [--preset-dir <dir>] [-f <file>] [--base <base-file>]`.
- Prompt from the selected preset manifest and validate answers with the existing parameter rules.
- Preview the Compose and artifact plan and require explicit approval before applying it.

## Capabilities

### New Capabilities

- `preset-wizard`: Interactive preset configuration and approval.

### Modified Capabilities

None.

## Impact

The wizard is a text CLI adapter for the existing preset loader, planner and write transaction. Terminal input supports hidden secret answers.
