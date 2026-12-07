## 1. Kafka listener configuration

- [x] 1.1 Add the manifest parameter and keep the default endpoint stable.
- [x] 1.2 Render the internal bind address, advertised address and healthcheck with the selected port.
- [x] 1.3 Reject collisions with the controller and enabled external listener.
- [x] 1.4 Document the distinction between the internal and published host ports.

## 2. Verification

- [x] 2.1 Check generated configuration with the compiled CLI and Docker Compose.
- [x] 2.2 Verify an internal client can reach Kafka on the custom port when Docker runtime testing is available.
