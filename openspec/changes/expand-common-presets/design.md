## Decisions

1. Caddy proxies HTTP on a loopback host port by default. Setting a domain publishes HTTP and HTTPS and delegates certificate management to Caddy. Its data volume persists certificates.
2. MySQL requires explicit root and application credentials, limits root bootstrap access to localhost, and uses an authenticated TCP readiness probe. Data is stored in a named volume.
3. WireMock mounts one generated example mapping read-only and stays on the project network by default.
4. NATS keeps the client port on the project network by default. Its monitoring endpoint listens only inside the container on loopback. JetStream is explicit and uses a named volume.
5. The isolated runtime tests check HTTP through Caddy, MySQL application credentials, Core NATS request/reply, and JetStream persistence after restart.
