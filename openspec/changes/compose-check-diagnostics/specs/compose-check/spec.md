## ADDED Requirements

### Requirement: Summarize recognized Compose validation errors safely

RDT SHALL use fixed summaries and the canonical path `services.<service>.depends_on` when Docker Compose rejects the type of `depends_on` or reports an undefined service dependency in a recognized diagnostic. RDT SHALL retain the existing `invalid_compose` error code, failed-check exit status, and JSON v1 response shape. RDT SHALL omit raw Compose messages, project paths, service identifiers and interpolated values from these summaries.

#### Scenario: An invalid dependency field type is recognized

- **WHEN** Docker Compose rejects a project with a recognized `depends_on` type diagnostic
- **THEN** RDT identifies `services.<service>.depends_on` and advises using a list or mapping

#### Scenario: An interpolated dependency names an undefined service

- **WHEN** Docker Compose reports a recognized undefined service dependency diagnostic containing an interpolated service name
- **THEN** RDT identifies `services.<service>.depends_on` and explains that a dependency is undefined, with the interpolated name omitted

#### Scenario: A validation error is unfamiliar

- **WHEN** Docker Compose rejects a project with an unfamiliar diagnostic
- **THEN** RDT returns the generic `invalid_compose` message
