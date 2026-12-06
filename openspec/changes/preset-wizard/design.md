## Context

The preset manifest provides parameter metadata. The existing add operation prepares Compose edits and artifacts before handing them to the shared transaction.

## Decisions

- Keep the loaded manifest for the duration of a wizard run so the prompts, validation and rendering use the same schema.
- Use the existing dry-run diff for the confirmation prompt. Apply the same in-memory plan after approval and use the transaction's snapshot and conflict checks before publishing.
- Use terminal password input for secret fields. Report argument errors through the existing JSON envelope when the wizard is invoked with `--json`.
