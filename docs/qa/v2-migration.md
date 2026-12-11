# RDT Go v1.5.0 to v2 migration rehearsal

The macOS ARM64 rehearsal used Go 1.27.5 and Docker Compose 5.0.0-desktop.1. We built the old CLI from the `v1.5.0` tag and repeated the migration with the CLI from the locally packaged v2.0.0 candidate. Both builds used `CGO_ENABLED=0`.

The writable state requirement and the new meaning of extra positional arguments to `rdt add` can break v1 automation. These changes justify a major version even though CLI JSON and the gRPC contract stay at v1.

## Upgrade an existing project

1. Keep a verified copy of your v1.5.0 binary or archive. Record which Compose files, `.env`, project name and volumes the project uses. Back up files you intend to edit and any data you need to restore.
2. Select the same files for your first v2 preview. Use `-f` for a single file or `--base BASE -f OVERRIDE` when editing an override. Keep the Compose project name and volume names fixed so Docker Compose uses the existing data.
3. Give the account that applies changes writable project storage and a writable private state directory. Set an absolute `XDG_STATE_HOME` for portable or scrubbed environments that lack a usable home. For a POSIX runner, the same state path must be available to both the write and later history or undo calls. Review [state paths and permissions](../guide/history.md#storage-and-removal).

For a disposable POSIX project with `compose.yaml`, preview before applying.

```sh
rdt_state=$(mktemp -d)
env -i PATH="$PATH" XDG_STATE_HOME="$rdt_state" /path/to/rdt add postgres -f compose.yaml --dry-run
env -i PATH="$PATH" XDG_STATE_HOME="$rdt_state" /path/to/rdt add postgres -f compose.yaml
env -i PATH="$PATH" XDG_STATE_HOME="$rdt_state" /path/to/rdt history -f compose.yaml
```

Use a persistent private state directory for regular use. A dry run can succeed even when a write would fail to open the journal. If the CLI reports that changes applied but journal finalization failed, inspect the target and `rdt history` before retrying. [Interrupted writes](../guide/history.md#interrupted-writes)

## Rehearsal results

| Check | Observed on the candidate |
| --- | --- |
| Existing data | v1.5.0 generated the Redis project. A marker survived Compose down and up using the same project name and named volume. Between those calls, the v2 candidate added and undid changes and v1.5.0 still previewed an add on the restored file. |
| CLI JSON | `rdt --json preset list` returned the same parsed response as v1.5.0, including `schema_version: 1`. |
| Preview and validation | Single and batch dry runs left the state directory uncreated. A conflict in the second preset of a batch left the original Compose file unchanged. |
| Isolated state | With only `PATH` set, preview succeeded and apply returned `apply_error` before changing the project. Supplying an absolute writable `XDG_STATE_HOME` allowed the add and recorded it in history. |
| Undo | A PostgreSQL addition, a MongoDB and PostgreSQL batch, and a two-preset YAML bundle each restored the original Compose bytes exactly. Undo removed a file created in an empty project and refused repeated undo, an edited target, a byte-identical replacement and an addition with a companion file. |
| Journal | A batch produced one history entry. The synthetic token from the Compose environment was absent from every state file inspected. |

The diagnostics regression checks compared stdout, stderr and exit status before and after the extraction using v2 candidate builds. Lint and diagnose matched across 16 runs using valid Compose, malformed YAML, an unresolved variable and overlapping ports with a missing bind mount, each in text and JSON. `compose check` matched across eight runs using valid Compose, malformed YAML, an unresolved required variable and unavailable Docker, each in text and JSON.

For scripts, keep preset IDs together before flags. Batch IDs use defaults, and per-preset CLI options require a single ID. Move per-preset settings to `params` in a versioned YAML bundle. MCP's existing tools remain available alongside the new read-only tools. The gRPC v1 contract stays the same. [Batch usage](../guide/compose.md#add-several-presets-together) · [Integration contracts](../guide/integrations.md)

## Archive checks

The packaged candidate used the code from [474a433](https://github.com/Locker-Room-Tools/RDT-GO/commit/474a4332a7f63c46a812130f284e1ac8ebb503f4) with the v2.0.0 release notes. We verified all six SHA-256 checksums. Each archive included the three executables for its target architecture, release notes, the v1 Protobuf file, the license and third-party notices including SQLite.

To repeat the packaging check from a checkout containing the notes, run the following on macOS.

```sh
output="$(mktemp -d)/v2.0.0"
sh scripts/package-release.sh v2.0.0 "$output"
(cd "$output" && shasum -a 256 -c SHA256SUMS)
```

| Archive | Runtime checks |
| --- | --- |
| macOS ARM64 | All three version strings, catalog smoke tests, migration and undo, MCP and gRPC tests, and cross-interface preview comparisons. |
| macOS AMD64 | All three version strings and undo checks on Apple silicon, including a byte-identical file replacement. |
| Linux ARM64 and AMD64 | All three version strings, batch preview without state creation, apply, history and byte-for-byte undo in isolated containers on an ARM64 Docker host. |
| Windows ARM64 and x86-64 | Archive contents, executable architecture and checksums only. The Windows executables were not run in this rehearsal. |

## Roll back

If the latest operation is a reversible addition, run `rdt undo -f compose.yaml --dry-run`, review the diff, then run `rdt undo -f compose.yaml`. Use the state location and target from the apply. If RDT refuses the undo, recover the Compose files from your backup or version control. Review environment and companion files separately. If an interrupted undo leaves a staged file under `.rdt-add.lock`, inspect that file before removing the lock. [Undo and cleanup](../guide/history.md#undo-the-latest-addition)

To roll back the executable, close RDT processes and restore v1.5.0 from your verified archive, package manager or the portable updater's `.rdt-backup-*` directory. Restore any installed companion executables to the same version. Confirm `rdt --version` and run a dry run on the original project. Replacing the binary leaves project edits in place. Keep the same Compose project name and named volumes when restarting. [Manual installation and portable backups](../guide/install.md#update-a-portable-installation)
