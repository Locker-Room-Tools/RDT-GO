# 0005. Keep cleanup manual after preview

**Decision for v1.5.0** · [Issue #92](https://github.com/Locker-Room-Tools/RDT-GO/issues/92)

Keep `rdt compose cleanup-preview` read-only. Ordinary removal changes the selected Compose service entry only. Leave volumes, persisted data, environment files and generated artifacts under operator control.

After removing Prometheus, a user can review one tracked configuration file and delete it if no other stack uses it. After removing several services, a batch action could also save opening an environment file and deleting several generated keys. That second case carries more risk. A shell script or an unselected override can still depend on a key, and a user may have edited a generated configuration since preview.

Preview narrows the review to tracked candidates. Check the current diff, references outside the selected project and any local changes before deleting anything. Rerun preview after changing the selected files. Do not remove ambiguous candidates. If a manual edit fails, inspect the files already changed and review a fresh preview before continuing.

A future standalone action would need to lock the same project, reopen the exact selected files, verify provenance, ownership, file identity, unchanged contents and current references for every selection, and refuse stale or uncertain selections before the first write. It would also need recovery for a partially rewritten environment file and partially removed artifacts. The demonstrated savings do not justify that maintenance today. Reconsider if repeated bulk cleanup becomes a documented user workflow.
