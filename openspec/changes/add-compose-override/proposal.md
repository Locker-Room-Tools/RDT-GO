## Why

Adding a preset to a separate file with `-f` can silently replace a service when Docker Compose merges the file with an existing project. RDT needs a way to check the base file before generating the override.

## What Changes

- Allow `rdt add` to take an existing base with `--base` and an explicit override destination with `-f`.
- Check service and shared resource names in both files and preserve the base.
- Reuse the current dry-run and transaction for the override and generated files.

## Capabilities

### New Capabilities

- `compose-override`: Add a new service to an override for an existing Compose file.

### Modified Capabilities

None.

## Impact

Both files must live in the same project directory. Ordinary add and preset validation retain their current interfaces. Changes to existing services remain the responsibility of explicitly authored Compose overrides.
