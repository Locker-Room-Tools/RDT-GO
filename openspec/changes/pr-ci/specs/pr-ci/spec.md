## ADDED Requirements

### Requirement: Pull request quality gate

The repository SHALL define a GitHub Actions workflow for pull requests that runs the same `make check` gate used locally. The workflow SHALL use a pinned Docker Compose version and require Compose smoke validation.

#### Scenario: The runner has the pinned version

- **WHEN** the workflow runs on a pull request and Docker Compose is available at the pinned version
- **THEN** it runs formatting, lint, race and coverage tests, vulnerability checks and both compiled-binary smoke tests
- **AND** the CLI smoke test validates generated projects with Docker Compose

#### Scenario: Compose validation cannot run

- **WHEN** the pinned Docker Compose version cannot be installed or invoked
- **THEN** the workflow fails
