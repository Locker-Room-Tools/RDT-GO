## ADDED Requirements

### Requirement: Versioned local release archives

The repository SHALL provide a script that builds tagged-version binaries for Linux, macOS and Windows on amd64 and arm64. The binary archives SHALL include SHA-256 checksums, release notes, third-party notices and the gRPC contract.

#### Scenario: A maintainer prepares an archive set

- **WHEN** a maintainer runs the packaging script with a release version and a new output directory
- **THEN** it creates six archives and a checksum file locally
- **AND** the archived binaries report the supplied version
