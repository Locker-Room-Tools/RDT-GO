## Context

The Python implementation computes the Nginx bind mount in a strategy while declaring artifact destinations in the catalog. In v1, the preset folder owns both declarations. The project root is the directory containing the selected Compose file.

## Goals / Non-Goals

- Build one self-contained executable per target platform.
- Keep loading, validation and rendering identical for embedded and explicitly selected local presets.
- Preserve existing Compose text outside the insertion points. Limit support to additive changes and fail on conflicts.
- Defer startup and RAM comparisons until they can be measured.

## Decisions

1. Use a strict versioned YAML manifest and Go text templates. Pass only typed parameters and precomputed artifact paths. Templates have no shell hooks, environment lookup or network access.
2. Parse YAML nodes to locate the sections to extend. Insert rendered entries at those locations and verify the resulting document parses. The engine does not model Compose services in Go.
3. Build the whole plan before mutating files. Create artifacts without overwrite, then publish the Compose file last. Keep a journal of created paths for rollback on errors. Serialize RDT writers in the project directory.
4. Redact existing Compose content on changed lines and hide generated content for secret-bearing presets. Keep filenames and hunk counts available in preview. Secret parameters cannot control artifact paths.
5. Use Docker Compose as an optional verification tool during development. The CLI has no runtime dependency on Docker or Python.

## Risks / Trade-offs

- The transaction handles reported write failures. Crash recovery and coordination with external editors are outside v1.
- The preset format allows authors to specify container images and container settings. A local preset should come from a source the operator trusts.
