## Why

An existing Compose application expects its Kafka broker at `kafka:29092`. Adding the built-in Kafka preset with `publish=true` and `port=29092` leaves its internal listener at `kafka:9092`. Docker Compose accepts the merged model, but the client and the generated broker configuration point to different endpoints.

## What Changes

- Add an optional Kafka `internal_port` parameter for clients on the Compose network.
- Use the selected port for the internal bind address, advertised address and broker healthcheck.
- Reject port conflicts with active Kafka listeners before generating files.
- Keep the existing internal default and published host port behavior.

## Capabilities

### New Capabilities

- `kafka-preset-listener`: Select the Kafka port used by services on the Compose network.

### Modified Capabilities

None.

## Impact

The Kafka manifest and template expose one more parameter through the existing preset interfaces. Applications can keep their existing broker address when adding the preset.
