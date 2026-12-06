# RDT

RDT adds a service and its configuration files to a Compose project. The Go executable includes the built-in presets and runs without Python or Docker.

## Build and run

```sh
make build
./bin/rdt add postgres --dry-run
./bin/rdt add postgres -f compose.yaml
./bin/rdt add nginx-proxy -f compose.yaml --set config_dir=./custom
```

The default Compose file is `compose.yaml` in the current directory. With `-f`, the file's parent directory must exist and becomes the project root. RDT adds entries to existing YAML mappings, and refuses to overwrite a service, shared Compose resource, or generated artifact. Symlinks in artifact paths and a symlink at the Compose file are refused.

## Add to a Compose override

```sh
./bin/rdt add redis --base compose.yaml -f compose.dev.yaml --dry-run
./bin/rdt add redis --base compose.yaml -f compose.dev.yaml
docker compose -f compose.yaml -f compose.dev.yaml config --quiet
```

`--base` takes an existing regular file and requires an explicit `-f` override path in the same directory. RDT checks both files for service and resource-name conflicts and writes only the override and any generated artifacts. Keep the base first when invoking Compose so that relative paths resolve against the project directory.

Compose files using top-level `include` need a separate workflow because they can introduce service and resource names from other files.

## Override an existing service

For a service named `app` in the base file:

```sh
./bin/rdt compose override app --base compose.yaml -f compose.prod.yaml \
  --image nginx:alpine --clear-ports --dry-run
./bin/rdt compose override app --base compose.yaml -f compose.prod.yaml \
  --image nginx:alpine --clear-ports
docker compose -f compose.yaml -f compose.prod.yaml config --quiet
```

Supply either or both options. `--image` writes a literal image reference. Choose an image compatible with the service's configuration and data volumes. `--clear-ports` emits `ports: !reset []` so Compose removes published ports even when the base declares them. RDT preserves other fields already present in the override and reports a conflict if it already defines a requested field.

Postgres references `POSTGRES_USER`, `POSTGRES_PASSWORD`, and `POSTGRES_DB`. Supply those values through the shell or your Compose environment when running Docker Compose. Nginx uses `upstream=app:8000` by default. Set `--set upstream=service:port` to target the service on your Compose network.

| Preset | Storage and access defaults |
| --- | --- |
| `postgres` | Named data volume and loopback host port. |
| `nginx-proxy` | Read-only config mount and a published HTTP port for proxy traffic. |
| `caddy` | Reverse proxy on loopback HTTP by default. An explicit `domain` enables public HTTP and HTTPS. |
| `mysql` | Named data volume, explicit root and application credentials, and network-only MySQL access by default. |
| `redis` | AOF on a named volume. Access stays on the Compose network unless `publish=true` is set. This config assumes a trusted network. Configure Redis ACLs for shared networks. |
| `prometheus` | Named data volume, read-only self-scrape config and loopback UI. Set `publish=false` for Compose-network-only access. |
| `rabbitmq` | Named data volume and Compose-network-only AMQP. Use `publish=true` for loopback access. |
| `nats` | Core NATS on the project network. Enable `jetstream=true` to store streams on a named volume. |
| `wiremock` | Mock HTTP server with a generated `GET /hello` stub. Accessible on the project network by default. |

Compose requires `RABBITMQ_USER` and `RABBITMQ_PASSWORD` when starting RabbitMQ in single-user development mode. To provision multiple users and vhosts, use `--set definitions_file=./rpc-definitions.json` and supply the file before starting the service. See the [RPC permissions example](examples/rabbitmq-rpc/README.md).

MySQL initializes `MYSQL_DATABASE` and the application account `MYSQL_USER` using distinct `MYSQL_PASSWORD` and `MYSQL_ROOT_PASSWORD` values provided through the Compose environment. Use the application account for requests from other containers. Set `publish=true` on MySQL, WireMock or NATS to publish its client port on loopback. WireMock and the generated NATS configuration assume a trusted project network. The NATS monitoring endpoint listens only on loopback inside its container.

To try the proxy and test stub together:

```sh
./bin/rdt add wiremock
./bin/rdt add caddy --set upstream=wiremock:8080
docker compose up -d --wait
curl http://127.0.0.1:8081/hello
```

Set `domain` to a public hostname to use Caddy's automatic HTTPS. Point its DNS records at the host and make TCP ports 80 and 443 reachable. Preserve the Caddy data volume across container recreation. When an editor replaces the mounted Caddyfile atomically, recreate the container to load the new inode. See [Caddy's automatic HTTPS requirements](https://caddyserver.com/docs/automatic-https) and the [official image's bind-mount notes](https://hub.docker.com/_/caddy).

## Use a local preset

```sh
./bin/rdt add example-web --preset-dir ./examples/presets -f example.yaml \
  --set image=nginx:stable-alpine --set port=8181 --set config_dir=./example-config
```

`--preset-dir` selects a catalog. The requested ID resolves to a subdirectory within that catalog. To add a preset, create a directory containing `preset.yaml` and the referenced templates. Use the same structure under `internal/preset/builtin/` to embed it on the next build. The local example shows the complete layout.

Check a preset in memory before adding it. The command accepts the same catalog and parameter overrides as `rdt add`.

```sh
./bin/rdt preset validate example-web --preset-dir ./examples/presets --set port=8181
```

Validation checks the manifest, parameter values, artifact paths, rendering and Compose fragment structure. For the full Docker Compose check, generate the project in a temporary directory and run `docker compose -f <compose-file> config --quiet` on it. Use `rdt add --dry-run` with the target project to check conflicts.

A v1 manifest declares `format_version: 1`, a matching `id`, a `compose` template, optional `parameters`, and optional `files`. Parameters declare `type: string|integer|boolean` and may have a typed YAML `default`, `required: true`, or `secret: true`. Required parameters need a value when no default is declared. Optional parameters without a default use the zero value of their type. Overrides use repeated `--set key=value` flags, with the last value winning for a key. Boolean overrides are `true` or `false`. Integers are base 10.

Integer declarations can set inclusive `min` and `max` limits, for example `port: {type: integer, default: 8080, min: 1, max: 65535}`. Specify either limit on its own or both together. The default and the resolved value must fall within the limits.

Templates use Go `text/template` with `.Params.<key>` and the `quote` helper for string values in YAML. The rendered Compose fragment defines exactly one service and can also declare volumes, networks, configs, and secrets. Each item in `files` has a template `source` and a project-relative `path`. Use `.Files.<key>` for the path in Compose, including the `./` prefix needed for bind mounts. Output path templates receive only non-secret parameters. Preset templates receive no environment variables.

Dry-run shows the file changes and redacts existing text on changed lines. When a preset uses a secret parameter, dry-run redacts its generated content too. Use Compose environment references for credentials when possible. A literal secret supplied with `--set` is part of the command invocation and can be visible in shell history or the process list.

Rendering errors identify the source file or the `files.<key>.path` field in the manifest. When available, the line number is relative to that template. Diagnostics omit template expressions and parameter values.

RDT serializes its own writes with a project lock. Apply writes artifacts first and publishes Compose last. It rolls back files and directories created by the current invocation if a write fails. A killed process can leave its artifacts and lock behind. Inspect the project before removing a stale `.rdt-add.lock` directory. When editing Compose externally, wait for the command to finish.

## Verify locally

```sh
make check
npx --yes --package=@fission-ai/openspec@2.3.0 openspec validate bootstrap-go-preset-engine --strict
```

The gate checks gofmt, go vet, Staticcheck, race-enabled tests, at least 80% overall statement coverage, and reachable Go vulnerabilities via govulncheck. The smoke test runs the compiled CLI with an empty environment and validates generated files when Docker Compose is installed. Developer checks can download tools and vulnerability data. The executable does not download tools at runtime.

`make runtime-test` starts isolated Docker Compose projects and removes their containers and volumes after testing. The suite checks Postgres, Nginx, Redis, Prometheus and RabbitMQ, plus HTTP through Caddy to WireMock, a MySQL application query, Core NATS request/reply and JetStream persistence after restart. Docker may pull the images. Set `RDT_TEST_<SERVICE>_IMAGE` to use an explicit local image or registry mirror, for example `RDT_TEST_MYSQL_IMAGE`. The two Nginx presets share `RDT_TEST_NGINX_IMAGE`.

To run the Linux executable in a scratch container with no shell, network, Python or Docker CLI, use the commands below on an arm64 Docker host. Set `GOARCH=amd64` for an x86-64 Docker host.

```sh
scratch=$(mktemp -d)
mkdir "$scratch/image" "$scratch/project"
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o "$scratch/image/rdt" ./cmd/rdt
printf 'FROM scratch\nCOPY rdt /rdt\nENTRYPOINT ["/rdt"]\n' > "$scratch/image/Dockerfile"
image=$(docker build --network=none --quiet "$scratch/image")
docker run --rm --network=none --read-only \
  --mount "type=bind,src=$PWD/examples/presets,dst=/presets,readonly" \
  --mount "type=bind,src=$scratch/project,dst=/project" \
  "$image" add example-web --preset-dir /presets -f /project/compose.yaml --set config_dir=./custom
test -s "$scratch/project/custom/default.conf"
docker compose -f "$scratch/project/compose.yaml" config --quiet
```
