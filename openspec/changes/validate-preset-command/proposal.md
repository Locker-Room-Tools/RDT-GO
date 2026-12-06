## Why

Preset authors need to check a template before adding it to a Compose project. The existing dry-run command checks the target project too, which makes the result depend on existing services and files.

## What Changes

- Add `rdt preset validate <id> [--preset-dir <dir>] [--set key=value]...`.
- Validate the manifest, parameter resolution, artifact paths, rendering, and Compose fragment structure in memory.
- Exercise this command against the shipped presets in the compiled CLI smoke test.

## Capabilities

### New Capabilities

- `preset-authoring`: Validate embedded or local presets independently of a project.

### Modified Capabilities

None.

## Impact

Authors can run the check without Docker or a Compose project. Docker Compose validation remains a separate check on the generated project.
