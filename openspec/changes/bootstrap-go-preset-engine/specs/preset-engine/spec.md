## ADDED Requirements

### Requirement: Noninteractive preset selection and rendering

The CLI SHALL add exactly one service from a version 1 embedded or explicitly selected local preset. Both sources SHALL share manifest validation, typed parameter resolution and rendering.

#### Scenario: Add an unregistered local preset

- **WHEN** the operator invokes the compiled binary with a valid local preset directory and valid overrides
- **THEN** RDT creates the Compose project and declared files without fetching anything or invoking Docker or Python

#### Scenario: Reject invalid inputs

- **WHEN** an override is unknown or has the wrong type, or a required value is missing
- **THEN** RDT identifies the parameter and leaves the project unchanged

### Requirement: Additive project updates

RDT SHALL preserve unrelated Compose content including comments, anchors, extensions and literal environment references. It SHALL reject existing service names and artifact targets. Artifact paths SHALL stay within the project including when symlinks are present.

#### Scenario: Use a custom Nginx config directory

- **WHEN** the operator adds Nginx proxy with `config_dir=./custom`
- **THEN** RDT creates `./custom/nginx.conf` and the Compose bind source points to that file

#### Scenario: Preserve an existing artifact

- **WHEN** an artifact target already exists
- **THEN** RDT reports the conflict and preserves the existing file and Compose project

### Requirement: Preview and rollback

RDT SHALL resolve rendering and conflicts before writing. Dry-run SHALL print a diff without writing or showing secret values. If an apply fails after writing files, RDT SHALL roll back its earlier writes.

#### Scenario: Preview a secret-bearing preset

- **WHEN** the operator requests dry-run for a preset with a secret parameter
- **THEN** RDT displays the proposed changes with generated content redacted and leaves the project untouched

#### Scenario: Fail after creating an artifact

- **WHEN** a filesystem error interrupts apply after an earlier artifact was created
- **THEN** RDT removes the new files and directories it created and preserves the original Compose file
