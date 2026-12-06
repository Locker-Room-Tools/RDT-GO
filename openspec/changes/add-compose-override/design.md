## Context

Compose resolves relative paths against the first file. RDT resolves artifact paths relative to its output project directory.

## Decisions

1. Require an existing regular base file and an explicit, distinct override path in the same directory. Check file identity to handle different spellings or aliases of the same file.
2. Check names in the base and override using the current YAML lookup rules, including YAML merges. Reject top-level `include` in override mode because it can introduce names from files outside this check. Reject reset and replacement directives in the preset fragment so that a new override cannot remove unrelated settings.
3. Edit only the override and keep artifact paths relative to the project. Recheck the base before publication while holding the project lock. Apply keeps the current rollback behavior.
4. Compose owns the merge and semantic validation of multiple files. Use its CLI in the smoke test when available.
