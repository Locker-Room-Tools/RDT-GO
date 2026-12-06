## Why

Runtime checks can catch issues beyond Compose syntax. Redis and Prometheus exercise persistence and config mounts, and RabbitMQ needs a declarative way to provision separate application identities and RPC permissions.

## What Changes

- Embed Redis, Prometheus and RabbitMQ presets.
- Support RabbitMQ startup definitions for multiple users and vhosts plus a credentials-based setup for local development.
- Provide an RPC definitions example and verify its permissions over AMQP.
- Check every shipped preset with Docker Compose and provide opt-in container runtime tests.

## Capabilities

### New Capabilities

- `service-presets`: Generate and validate container configurations for Redis, Prometheus and RabbitMQ.

### Modified Capabilities

None.

## Impact

The new services use the existing v1 manifest and renderer. Runtime validation requires a Docker daemon and may pull images. RDT still generates files without Docker.
