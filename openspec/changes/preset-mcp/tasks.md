## 1. MCP adapter

- [x] 1.1 Build the optional stdio executable with read-only catalog, validation and preview tools.
- [x] 1.2 Reuse the JSON parameter decoder and the existing RDT operations.
- [x] 1.3 Document client setup and path selection.

## 2. Verification

- [x] 2.1 Check argument validation, exact integers, secret redaction, path confinement and preview without writes.
- [x] 2.2 Smoke-test the compiled executable over stdio as part of the local quality gate.
- [x] 2.3 Verify the regular CLI excludes the MCP SDK.
