## 1. Capture the compatibility baseline

- [ ] 1.1 Cover the [migration matrix](design.md) with all 14 named presets, all six pairs in both orders, two compatible providers, unlinked pgAdmin and rejected unsupported IDs.
- [ ] 1.2 Capture expected Compose and companion file contents for base and selected profiles. Include Kafka defaults, distinct internal and host ports, listener conflicts and editor text input.
- [ ] 1.3 Assert that incorrect references, reserved overrides, inactive profile errors and resource conflicts leave project and managed files untouched.

## 2. Declare and resolve built-in links

- [ ] 2.1 Add strict instance metadata validation in `internal/preset`. Test malformed, duplicate, missing, secret and incompatible fields, source restrictions and invalid provider graphs.
- [ ] 2.2 Annotate the 14 built-ins. Verify provider healthchecks and port defaults. Replace the eligibility and storage switches.
- [ ] 2.3 Use the declarations in `internal/add` for direct binding and export candidate selection. Preserve typed defaults, request immutability, dependency injection, ownership and export guards.
- [ ] 2.4 Compare validate, add, plan, apply, verify, MCP and gRPC previews on equivalent inputs. Confirm an existing managed project has an empty plan after upgrade.

## 3. Make the rules visible

- [ ] 3.1 Extend the human-readable `preset show` output and reference diagnostics. Test zero, one and several eligible targets, stable ordering and redaction. Preserve existing machine-readable contracts.
- [ ] 3.2 Drive named editor choices and confirmed suggestions from the declarations. Test duplicate suppression, optional unlinking, saving all profiles and unchanged v1 suggestions.
- [ ] 3.3 Document reference selection with the events and SQL examples. Explain the scope of named support and why published ports do not select internal endpoints.

## 4. Verify the release candidate

- [ ] 4.1 Run `go test ./...` and `go test ./cmd/rdt -run '^TestShippedBundleExamples$' -count=1 -v`. Preserve the 12 baseline configurations, nine exact round trips and three expected export refusals (`queues`, `prometheus-grafana`, `inventory-profiles/development`).
- [ ] 4.2 Compare baseline and candidate outputs in temporary directories, including companion files. Run the normal repository CI before merging to `dev`.
