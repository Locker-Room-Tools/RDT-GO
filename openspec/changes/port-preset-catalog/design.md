## Decisions

1. Use the preset IDs from RDT 2.1.1 at `82cd9bf` as the migration inventory. Keep the existing Go presets and use the same v1 loader for each new directory.
2. Use Compose interpolation for credentials and license acceptance. Keep data services on the project network by default and bind published ports to host loopback.
3. Render configuration and web samples as tracked preset outputs. Use each rendered path for its mount, including its parent directory when the service serves a directory.
4. Configure Traefik through the file provider. Use existing Compose services as upstreams for Kafka UI, Keycloak and the database consoles. Allow Filebeat and Logstash to run independently with console output or connect to a stack.
5. Check every default configuration and representative alternate modes with the compiled binary and Docker Compose.
