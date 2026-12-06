# RabbitMQ with separate RPC identities

The example provisions two application callers, `alice` and `bob`, and a separate `worker` in the `rpc` virtual host. Each runs with a distinct credential and an empty management tag list. For tenants or environments that should have independent topology and permissions, use separate vhosts and separate identities. Start from RabbitMQ's [production deployment guidelines](https://www.rabbitmq.com/docs/production-checklist).

## Run the example

Copy [definitions.example.json](definitions.example.json) to `rpc-definitions.json` in the directory containing the Compose file. Replace all three `REPLACE_*_HASH` placeholders with RabbitMQ SHA-256 password hashes from separately generated credentials. Generate hashes with `rabbitmqctl hash_password` or another method in the [RabbitMQ password documentation](https://www.rabbitmq.com/docs/passwords#computing-password-hashes). Keep the file privately readable by the broker and out of version control. Give the plaintext credentials to the corresponding applications through their secret store.

From the project directory, with `rdt` on your PATH:

```sh
rdt add rabbitmq --set definitions_file=./rpc-definitions.json
docker compose config --quiet
docker compose up -d --wait rabbitmq
```

Clients on the Compose network connect to `rabbitmq:5672` and select vhost `rpc`. For clients on the Docker host, add `--set publish=true` when generating Compose to publish on `127.0.0.1`. Use TLS for broker traffic beyond trusted local networks. The preset's default image has no management UI.

## RPC permissions

| Identity | Publishes to | Reads from |
| --- | --- | --- |
| `alice` | `rpc.requests` with routing key `alice` | `rpc.replies.alice` |
| `bob` | `rpc.requests` with routing key `bob` | `rpc.replies.bob` |
| `worker` | `rpc.replies` | `rpc.work` |

The template topology is provisioned in the definitions. Clients publish to the named request exchange and read their assigned queues. They do not declare queues or exchanges. The worker routes responses from the broker-delivered `routing_key` of the request and copies its `correlation_id`. The client-supplied `reply_to` field has no authority over where the worker sends the response. RabbitMQ checks both exchange access and the topic routing key. See [RabbitMQ access control](https://www.rabbitmq.com/docs/access-control#topic-authorisation).

For another caller, add a user with a distinct password hash, an entry in `permissions`, an entry in `topic_permissions`, and a reply queue and binding. Use a single routing component such as `client-3`. Give the user a topic write pattern matching only that component and a queue read pattern matching only their reply queue. Exact patterns should be anchored and escape dots in resource names.

Use a unique correlation ID per request. Treat retries as potentially duplicating work and make RPC handlers idempotent where requests change state. For production workflows, plan acknowledgments, confirms, timeouts and abandoned reply handling. If you choose Direct Reply-To, review its [at-most-once reply guarantees](https://www.rabbitmq.com/docs/direct-reply-to) and retest permissions with the actual client library.

Startup definitions initialize the broker. For credential rotation or account revocation on an existing volume, use the broker's account operations and verify the resulting permissions. Removing an entry from the JSON does not remove a live account. See [RabbitMQ definition import](https://www.rabbitmq.com/docs/definitions#import-definitions-at-node-boot-time).
