## Why

A general-purpose catalog needs common choices for HTTP ingress, relational databases, test doubles and messaging.

## What Changes

- Add Caddy, MySQL, WireMock and NATS as embedded presets.
- Use loopback for local host publication and require an explicit Caddy domain for public HTTPS.
- Include a ready-to-use WireMock stub and optional persistent NATS JetStream.
- Verify generated files and add functional Docker tests.

## Capabilities

### New Capabilities

- `common-presets`: Generate and validate Caddy, MySQL, WireMock and NATS services.

### Modified Capabilities

None.

## Impact

The new services use the existing v1 directory format. Docker is needed for the runtime tests. The RDT CLI remains independent of Docker.
