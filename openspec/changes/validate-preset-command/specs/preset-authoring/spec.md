## ADDED Requirements

### Requirement: Standalone preset validation

RDT SHALL validate an embedded or local preset from its ID, an optional catalog directory and repeated parameter overrides. It SHALL use the same manifest, parameter, template, artifact path and Compose fragment validation as add.

#### Scenario: Validate a preset without a project

- **WHEN** an author validates a well-formed preset
- **THEN** the command reports success without reading any project Compose file or writing rendered output

#### Scenario: Reject invalid rendered Compose

- **WHEN** rendering succeeds but the fragment violates the preset Compose rules
- **THEN** the command exits unsuccessfully and avoids exposing rendered secrets

#### Scenario: Validate the shipped catalog

- **WHEN** the compiled CLI smoke suite runs
- **THEN** it validates every shipped built-in and local example preset without invoking Docker on behalf of the command
