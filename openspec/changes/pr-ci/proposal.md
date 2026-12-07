## Why

Pull requests need automatic feedback from the existing quality gate, including validation of generated Compose projects.

## What Changes

- Run `make check` on GitHub pull requests with the Go toolchain declared in `go.mod`.
- Pin Docker Compose and fail the job if Compose validation cannot run.

## Capabilities

### New Capabilities

- `pr-ci`: Run the quality gate for GitHub pull requests.

### Modified Capabilities

None.

## Impact

The workflow uses the existing formatting, lint, test, coverage, vulnerability and smoke targets. Local smoke runs can still validate generation on machines without Docker Compose.
