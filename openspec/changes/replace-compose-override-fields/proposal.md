## Why

Operators updating an existing deployment override need to change its image or clear its published ports while preserving the other deployment settings.

## What Changes

- Add `--replace` to `rdt compose override` for explicitly defined `image` and `ports` values.
- Preserve the conflict by default and refuse inherited or shared YAML edits.
- Preview replacement with the existing redacted dry-run output.

## Capabilities

### Modified Capabilities

- `service-override` supports explicit replacement of the two editable fields.

## Impact

The command only writes the selected override file. Image validation and Docker Compose merge behavior continue to apply.
