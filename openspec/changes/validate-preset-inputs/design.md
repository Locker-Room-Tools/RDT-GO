## Context

The preset engine validates integer types but currently accepts values such as port 70000. Template failures use generic messages because Go template errors can contain expressions and sensitive data.

## Goals / Non-Goals

- Validate optional numeric constraints in the shared preset resolver for embedded and local presets.
- Report which template failed and its line when available. Keep raw diagnostics out of the CLI output.
- Keep this change limited to preset validation. The Compose schema and the preset catalog are outside the change.

## Decisions

1. Add optional signed 64-bit `min` and `max` values to integer parameter declarations. Validate both the declared default and the effective value. Keep the existing default resolution rules.
2. Report parameter names and failed limits for ordinary parameters. Report a range failure without numbers for parameters marked `secret`.
3. Report the preset-relative source filename or the manifest field for a path template. Extract only a numeric line from the Go template error prefix, and fall back to source-only diagnostics if the prefix changes.

## Risks / Trade-offs

- The format of Go template errors may change. The fallback keeps the error useful without exposing raw template diagnostics.
- New manifests that use bounds require a binary that supports the new fields.
