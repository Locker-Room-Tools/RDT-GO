---
title: Project history
---

# Project history

```sh
rdt history
rdt --json history -f ./my-project/compose.yaml
rdt history show 12 -f ./my-project/compose.yaml
rdt --json history show 12
```

History lists the latest operations first for the directory containing the selected Compose file. The default is the current directory. Base and override files in one directory share history, and directory symlink aliases point to the same history. Moving the project to a new directory starts a new journal.

By default, successful adds, removals, service overrides, and environment-file writes create one entry each. A batch produces one entry for the whole apply. A dry run or declined confirmation leaves history untouched. The journal retains the newest 100 completed or interrupted operations per project.

Each entry records the time, operation, target filename and file count. SQLite stores keyed file fingerprints and the byte ranges inserted during eligible additions. New eligible additions with companion files also record their paths, file modes, and keyed proofs of content and file identity. The private key is kept in a separate file. Credentials, environment values, diffs, and file contents stay out of the database and SQLite's temporary files.

`history show` displays a retained entry and explains whether `undo` can be planned for it. IDs belong to one project. Use `-f` to select the same directory you used to list the entry. A missing or expired ID returns an error.

In the terminal UI, press uppercase **H** in the preset catalog to open project history. Press **F3** to select a different project's Compose file, or select an entry and press **Enter** for its details. For an eligible entry, press **p** to open the redacted undo preview. Press **Esc** to cancel, or press **Tab** to focus **Confirm Undo** and then **Enter** to apply that preview. The confirmation applies to the recorded target shown in the preview. If the project or operation has changed, return to history and build a fresh preview.

The JSON detail has `entry`, `state_dir`, `undo_eligible`, and `undo_reason` fields. The entry's `reversible` flag records whether RDT saved an inverse. Current eligibility also requires the latest committed entry, a supported operation, and a Compose target that passes the undo checks. Eligibility reflects the time of inspection. Undo checks the project and target again when applying changes.

## Generate without history

Use `rdt add redis --no-history`, `rdt add redis postgres --no-history` or `rdt add --bundle stack.yaml --no-history` for one-off generation. The command skips opening the project journal, including recovery of earlier operations. It keeps project locking, collision checks, rollback on write errors and the existing `.rdt-cleanup` records for generated files.

These writes have no history entry or automatic crash recovery. Inspect partial files manually after an interruption. A change to a previously recorded file can also make its earlier entry ineligible for undo. Normal writes still report journal errors. Managed `bundle apply` always needs the journal to verify ownership.

## Storage and removal

A first compound record upgrades a 2.0 journal to the format used by RDT 2.1. The first managed bundle write upgrades the journal to schema version 3, which requires RDT 2.4 or later. Each successful managed change records one `bundle_apply` operation. Planning and identical replays leave the journal unchanged.

RDT stores keyed fingerprints for managed identities, source pins and generated resources. These records survive the 100-entry history limit. Keep the journal and its key together. Deleting the state directory also removes ownership, so existing resources will block future managed writes.

The history output includes the project state directory. It contains `history.sqlite3`, `fingerprint.key`, and any SQLite transaction files. The directory is named by a hash of the resolved project path. On Unix, RDT creates state directories with owner-only permissions and files with mode `0600`. Windows uses the current user's local application data directory and its inherited access controls.

The state directory is under `$XDG_STATE_HOME/rdt/history` when `XDG_STATE_HOME` is an absolute path. The default is `~/.local/state/rdt/history` on Linux, `~/Library/Application Support/rdt/history` on macOS, and `%LOCALAPPDATA%\rdt\history` on Windows. To remove a project's history, close its RDT commands and delete its reported state directory.

## Interrupted writes

An active write may appear as pending. If RDT exits during a write, the next history listing checks the target. A match for both the intended contents and the prepared file's identity can recover the committed entry. A missing target or a verified mismatch leaves an interrupted entry and the project files available for inspection. If reading the target fails, the entry stays pending so recovery can be retried. See [file writes and recovery](compose.md#file-writes-and-recovery) for handling a stale project lock.

`history show` reports pending entries as recorded. Run `rdt history` to check for recovery after a write has ended.

If SQLite cannot start a history entry, RDT stops before applying the edit. A failure during finalization reports that the edit applied and leaves the entry available for recovery.

## Undo the latest addition

```sh
rdt undo --dry-run
rdt undo
rdt --json undo -f ./my-project/compose.yaml --dry-run
```

Undo uses the latest operation in the current project. Supply `-f` to select a project in another directory or require a specific target file. Preview shows a redacted diff. Running without `--dry-run` applies the inverse and records the undo in history.

RDT can undo an add or add batch when it created the Compose file or only inserted bytes into an existing file. Undo removes a file created by RDT or restores the previous bytes of an existing file. It can also remove eligible companions created by the same operation, such as the two configuration files from the shipped Prometheus and Grafana bundle. Older single-file additions retain their existing undo support. Older multi-file entries lack the ownership records needed for automatic deletion.

Undo rechecks file contents and identity under the project write lock. An edited, replaced, or linked companion blocks the entire undo. RDT also checks for surviving references in the restored Compose file, its recorded base, and other YAML files within the project directory. Unreadable YAML, symlinks, external Compose layers, and dynamic paths can require manual cleanup. Check separately for references from external projects, custom Compose files without a YAML extension, and running containers.

Undo requires a filesystem that supports hard links so it can publish or restore a file without overwriting a path created by another writer. The project lock serializes RDT writes. Wait for undo to finish before editing project files in other tools. Companion directories, runtime containers and volumes, and environment files remain available for manual cleanup. An undo entry ends the sequence.

If a companion undo is interrupted, confirm that the writer has exited and run `rdt doctor`. Keep the lock and inspect both the current project paths and the saved copies in `.rdt-add.lock/companions/`. The staging directory mirrors the companions' original paths. The original Compose file may also be in the lock. Copy any files you need to recover to a separate location first and inspect conflicting paths before restoring files. Follow [file writes and recovery](compose.md#file-writes-and-recovery) for the stale lock.

## Diagnose the project

```sh
rdt doctor
rdt --json doctor -f ./my-project/compose.yaml
```

Doctor defaults to `compose.yaml` in the current directory. It reports the selected project and Compose paths, Unix mode bits, project lock indicators, the history state directory, and any pending or interrupted operation IDs. On Linux and macOS, it checks whether the running account has read, write, and search access to the project directory. A project with a Compose file and no journal can be healthy. Doctor leaves existing project files and journal records untouched. Use `rdt compose diagnose` for Compose configuration diagnostics.

The JSON result has a `status` of `healthy` or `needs_attention`, with `checks` and `operations` arrays. Each check identifies its subject and status and includes a path, mode bits, or guidance when available. The process exits with status 0 for a healthy project and 1 for a project that needs attention. Invalid arguments exit with status 2 in JSON mode and 1 in text mode.

If Doctor finds a project lock, check for a running RDT writer. The lock can remain after an interruption. Once the writer has exited, run `rdt history -f ./my-project/compose.yaml` to check whether a pending entry can be recovered. Inspect files left inside the lock before following [file writes and recovery](compose.md#file-writes-and-recovery).

If Doctor reports inaccessible or incompatible history, preserve the reported state directory. Check permissions on its directories and files. If recovering from a backup, keep `history.sqlite3` and `fingerprint.key` from the same backup together.
