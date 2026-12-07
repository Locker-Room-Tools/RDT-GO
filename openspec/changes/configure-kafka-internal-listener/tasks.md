## 1. Kafka listener configuration

- [ ] 1.1 Add the manifest parameter and keep the default endpoint stable.
- [ ] 1.2 Render the internal bind address, advertised address and healthcheck with the selected port.
- [ ] 1.3 Reject collisions with the controller and enabled external listener.
- [ ] 1.4 Document the distinction between the internal and published host ports.

## 2. Verification

- [ ] 2.1 Check generated configuration with the compiled CLI and Docker Compose.
- [ ] 2.2 Verify an internal client can reach Kafka on the custom port when Docker runtime testing is available.
