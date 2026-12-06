## Context

The Python catalog provides Redis, Prometheus and RabbitMQ presets. RabbitMQ's startup definitions can provision broker identities and topology without introducing account management into RDT.

## Goals / Non-Goals

- Add each service as a preset folder using the existing Compose and artifact pipeline.
- Keep Redis and RabbitMQ ports internal by default. Allow explicit loopback access. Publish the Prometheus UI on loopback by default.
- Verify a RabbitMQ RPC request and reply plus denied operations with actual application credentials.
- Leave broker clustering, TLS certificate provisioning, credential rotation and remote deployments to the operator.

## Decisions

1. Redis uses a named volume with append-only persistence. Prometheus stores its TSDB in a volume and mounts a minimal self-scrape config read-only.
2. RabbitMQ mounts a modeled config and optionally imports user-supplied definitions with the local filesystem backend. The user supplies hashes and topology through the definitions file. Without definitions, Compose requires explicit credentials.
3. The RPC example predeclares exchanges and queues. Callers can publish to only their own request routing key and consume only their reply queue. A worker consumes requests and uses the broker-provided routing key to route replies. Application users have no management tags or configure rights.
4. Compose validation stays in the lightweight smoke suite. The optional runtime suite starts isolated projects and cleans them up.

## Risks / Trade-offs

- Boot-time definition import does not reconcile deleted accounts. Operators must revoke or rotate accounts explicitly on an initialized broker.
- Redis without ACLs is suitable only on a trusted network. Prometheus uses local HTTP, and RabbitMQ uses AMQP without TLS in this slice.
