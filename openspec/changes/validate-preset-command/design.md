## Context

`rdt add` already renders presets with typed parameters, checks artifact paths, and validates the rendered Compose fragment before merging it.

## Goals / Non-Goals

- Share the existing preset loading, rendering, fragment validation and secret-safe diagnostics.
- Leave project conflict checks in the add workflow.
- Keep Docker and service runtime validation in the smoke and integration suites.

## Decisions

1. Reuse the same flags for selecting a local catalog and supplying overrides. Only add accepts project-specific flags.
2. Extract the existing Compose fragment validation so that add and validate use the same structure rules.
3. Print a single success line. Keep template output and secret values out of the diagnostics, including YAML errors for secret-bearing presets.
4. Discover shipped preset manifests in the smoke test so the command also checks future presets with valid defaults. A preset with required parameters needs explicit overrides in the smoke test.
