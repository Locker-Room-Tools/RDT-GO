---
title: Project history
---

# Project history

```sh
rdt history
rdt --json history -f ./my-project/compose.yaml
```

History lists the latest operations first for the directory containing the selected Compose file. The default is the current directory. Base and override files in one directory share history, and directory symlink aliases point to the same history. Moving the project to a new directory starts a new journal.

Successful adds, removals, service overrides, and environment-file writes create one entry each. A batch produces one entry for the whole apply. A dry run or declined confirmation leaves history untouched. The journal retains the newest 100 completed or interrupted operations per project.

Each entry records the time, operation, target filename and file count. SQLite stores keyed file fingerprints and, for eligible additions, only the byte ranges inserted during the edit. The private key is kept in a separate file. Credentials, environment values, diffs, and file contents stay out of the database and SQLite's temporary files.

## Storage and removal

The history output includes the project state directory. It contains `history.sqlite3`, `fingerprint.key`, and any SQLite transaction files. The directory is named by a hash of the resolved project path. On Unix, RDT creates state directories with owner-only permissions and files with mode `0600`. Windows uses the current user's local application data directory and its inherited access controls.

The state directory is under `$XDG_STATE_HOME/rdt/history` when `XDG_STATE_HOME` is an absolute path. The default is `~/.local/state/rdt/history` on Linux, `~/Library/Application Support/rdt/history` on macOS, and `%LOCALAPPDATA%\rdt\history` on Windows. To remove a project's history, close its RDT commands and delete its reported state directory.

## Interrupted writes

An active write may appear as pending. If RDT exits during a write, the next history read checks the target. A match for both the intended contents and the prepared file's identity can recover the committed entry. A missing target or a verified mismatch leaves an interrupted entry and the project files available for inspection. If reading the target fails, the entry stays pending so recovery can be retried. See [file writes and recovery](compose.md#file-writes-and-recovery) for handling a stale project lock.

If SQLite cannot start a history entry, RDT stops before applying the edit. A failure during finalization reports that the edit applied and leaves the entry available for recovery.
