## Why

RDT needs a single Go executable and a preset format that lets contributors add a service without changing the CLI or engine.

## What Changes

- Add a noninteractive `rdt add` command with typed parameter overrides and dry-run preview.
- Ship Postgres and Nginx reverse proxy presets and an unregistered local example.
- Plan Compose and artifact changes before writing and roll back newly created files on failure.
- Establish a local quality gate for formatting, lint, tests, coverage, builds, and Go vulnerability scanning.

## Capabilities

### New Capabilities

- `preset-engine`: Render a directory-based preset and add one service to a Compose project with a safe preview and apply flow.

### Modified Capabilities

None.

## Impact

The Go project starts with a separate Git history and takes behavioral examples from Python RDT 2.1.1 at `82cd9bf`. The current scope covers `add`. Wizard, MCP, Smart Mapping, Jinja compatibility, a registry, migration of other presets, and removal or cleanup commands are outside this change.
