## Context

The Kafka preset uses separate internal, controller and optional external listeners. The existing `port` option controls the host port when external publishing is enabled.

## Decisions

- Default `internal_port` to `9092`. Use it in the internal bind address, advertised address and healthcheck. The preset's service name remains `kafka`.
- Reject `9093` because the controller always binds it. Reject `9094` when `publish=true` because the external listener then binds it. The published host port remains independent of the internal port.
- Use a compiled CLI smoke test for both publish modes. Check broker health and an internal client connection when running the Kafka integration suite.
