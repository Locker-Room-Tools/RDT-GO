## Why

Users need to remove services from Compose projects with the same preview and safe write behavior used by other RDT commands.

## What Changes

- Add `rdt remove <service> [-f <file>] [--base <base-file>] [--dry-run]`.
- Delete an explicit entry from the selected Compose file and report direct service dependents.
- Report whether the service is still present in the model formed by the supplied files.

## Capabilities

### New Capabilities

- `compose-remove`: Preview and remove an explicit service entry.

### Modified Capabilities

None.

## Impact

Removal uses the existing project transaction and JSON response. Related files, host resources and Compose data remain in place.
