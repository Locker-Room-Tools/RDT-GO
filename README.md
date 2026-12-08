# RDT Go

RDT is a Go CLI for generating, previewing, and validating Docker Compose projects. Use its built-in presets to add services and configuration files, preview changes to existing projects, and update Compose overrides. Preset discovery, file generation, and previews work without Docker. The `rdt compose check` command uses Docker Compose to validate a project.

## Install

Download the archive for your operating system and CPU architecture from [GitHub Releases](https://github.com/Locker-Room-Tools/RDT-GO/releases). Verify it against the release's `SHA256SUMS`, extract it, and put `rdt` (or `rdt.exe` on Windows) on your PATH. The archive also includes the optional MCP adapter and local gRPC server.

```sh
rdt --version
rdt preset list
rdt add postgres --dry-run
```

## Build from source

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

Supply either or both options. `--image` writes a literal image reference. Choose an image compatible with the service's configuration and data volumes. `--clear-ports` emits `ports: !reset []` so Compose removes published ports even when the base declares them. RDT preserves other fields already present in the override and reports a conflict by default if it already defines a requested field.

Use `--replace` to update explicitly defined fields for the selected service. RDT refuses fields inherited through a YAML merge or shared through an alias. Preview the update with `--dry-run` and rerun without it to apply.

```sh
./bin/rdt compose override app --base compose.yaml -f compose.prod.yaml \
  --image nginx:stable-alpine --replace --dry-run
```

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

## Preset catalog

List the available preset IDs and see which parameters a preset accepts.

```sh
./bin/rdt preset list
./bin/rdt preset show nginx-proxy
./bin/rdt preset list --preset-dir ./examples/presets
./bin/rdt preset show example-web --preset-dir ./examples/presets
```

`list` prints one ID per line in alphabetical order. `show` reads the manifest and prints parameter types, required values, declared defaults, and integer bounds. A dash in the default column means the manifest declares no default. Secret defaults are redacted. Both commands work without a Compose project or Docker.

The embedded catalog includes 35 presets.

| Category | Presets |
| --- | --- |
| Web and proxies | `nginx-proxy`, `nginx-static`, `nginx-spa`, `apache-static`, `apache-php`, `traefik`, `caddy` |
| Databases and caches | `postgres`, `mysql`, `mariadb`, `mssql`, `oracle`, `mongodb`, `redis`, `valkey`, `cassandra`, `influxdb` |
| Search and logging | `elasticsearch`, `opensearch`, `logstash`, `filebeat`, `kibana`, `seq` |
| Messaging and coordination | `kafka`, `rabbitmq`, `nats`, `zookeeper` |
| Identity and monitoring | `keycloak`, `prometheus`, `grafana` |
| Admin and testing | `pgadmin`, `phpmyadmin`, `kafka-ui`, `mongo-express`, `wiremock` |

### Starting services from presets

These are single-node development configurations. Databases, brokers, and collectors in this section stay on the Compose network by default. Their optional host ports bind to loopback. Web services and admin UIs in this section publish on loopback by default. Use `--set publish=false` to disable publication or `--set port=...` to avoid collisions. Review authentication, transport security, storage and backups before sharing a deployment.

Pass credentials through the Compose environment. Bootstrap credentials apply to new data volumes. Supply the following variables where relevant.

| Preset | Compose environment |
| --- | --- |
| `mariadb` | `MARIADB_ROOT_PASSWORD`, `MARIADB_DATABASE`, `MARIADB_USER`, `MARIADB_PASSWORD` |
| `mssql` | `MSSQL_SA_PASSWORD`, `MSSQL_ACCEPT_EULA=Y` after reviewing the SQL Server Developer license |
| `oracle` | `ORACLE_PASSWORD`. Optionally set both `ORACLE_APP_USER` and `ORACLE_APP_PASSWORD`. |
| `mongodb` | `MONGO_USER`, `MONGO_PASSWORD`, optional `MONGO_DB` |
| `influxdb` | `INFLUXDB_USER`, `INFLUXDB_PASSWORD`, `INFLUXDB_ADMIN_TOKEN` |
| `elasticsearch`, `opensearch` | `ELASTIC_PASSWORD` and `OPENSEARCH_PASSWORD`, respectively |
| `kibana` | `KIBANA_SYSTEM_PASSWORD`, `KIBANA_ENCRYPTION_KEY` (at least 32 characters) |
| `keycloak` | `KEYCLOAK_ADMIN`, `KEYCLOAK_ADMIN_PASSWORD`, and the three `POSTGRES_*` variables listed above |
| `grafana`, `pgadmin` | `GRAFANA_USER` and `GRAFANA_PASSWORD`, or `PGADMIN_EMAIL` and `PGADMIN_PASSWORD`, respectively |
| `mongo-express` | `MONGO_URL` (for example `mongodb://USER:URL_ENCODED_PASSWORD@mongodb:27017/?authSource=admin`), `MONGO_EXPRESS_USER`, `MONGO_EXPRESS_PASSWORD` |
| `seq` | `SEQ_ADMIN_PASSWORD`, `SEQ_ACCEPT_EULA=Y` after reviewing the Seq license |

- Static web presets generate example content in `site_dir`. `nginx-spa` falls back to `index.html`. Traefik routes to `upstream` using a generated file and runs without a Docker socket mount.
- Kafka uses KRaft standalone. Set `internal_port=29092` to move Compose-network clients to `kafka:29092`. The default internal port is 9092. Kafka UI starts read-only and defaults to `bootstrap_servers=kafka:9092`. Set `bootstrap_servers` to match a custom internal port. When `publish=true`, host clients connect at `localhost:<port>`. Port 9093 belongs to the controller and publishing also reserves port 9094 inside the container. ZooKeeper is available as a standalone service.
- Keycloak uses PostgreSQL in development mode. Start PostgreSQL first or use `db_host` and `db_port` to point it at another instance. For phpMyAdmin, `db_host` defaults to `mysql`. For Grafana, `prometheus_url` defaults to `http://prometheus:9090`.
- Elasticsearch uses authenticated HTTP for the local stack. Create the [Kibana service account password](https://www.elastic.co/guide/en/elasticsearch/reference/8.19/built-in-users.html) for `kibana_system` before starting Kibana. OpenSearch uses its demo TLS certificates and may need a [host setting for memory maps](https://docs.opensearch.org/2.19/install-and-configure/install-opensearch/docker/).
- Logstash listens for Beats and writes to stdout by default. With `elasticsearch_url`, set `LOGSTASH_ELASTICSEARCH_USER` and `LOGSTASH_ELASTICSEARCH_PASSWORD` for an account authorized to write to the destination.
- Filebeat reads `*.log` from `logs_dir` and defaults to console output. Set `logstash_address=logstash:5044` or `elasticsearch_url=http://elasticsearch:9200`. Logstash takes precedence if both are set. Direct Elasticsearch output requires `FILEBEAT_ELASTICSEARCH_USER` and `FILEBEAT_ELASTICSEARCH_PASSWORD`. The generated development setup mounts its own config read-only and lets Filebeat load it with the generating user's file ownership.
- Default SQL Server and Oracle XE images target Linux x86-64. An Oracle Free image on ARM64 uses different service names and requires compatible client settings. [SQL Server container support](https://learn.microsoft.com/en-us/sql/linux/sql-server-linux-docker-container-deployment?view=sql-server-ver16), [Oracle XE image support](https://github.com/gvenzl/oci-oracle-xe#oracle-xe-on-apple-m-chips).

Try Traefik with the Nginx SPA in a new project.

```sh
rdt add nginx-spa --set publish=false --set site_dir=./ui/site
rdt add traefik --set upstream=nginx-spa:80 --set port=8080
docker compose up -d --wait
curl http://127.0.0.1:8080/a/client/route
```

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

Templates use Go `text/template` with `.Params.<key>` and the `quote` helper for string values in YAML. A template can use `rejectParam "parameter_name"` to reject a combination of settings and report the declared parameter name. The rendered Compose fragment defines exactly one service and can also declare volumes, networks, configs, and secrets. Each item in `files` has a template `source` and a project-relative `path`. Use `.Files.<key>` for the path in Compose, including the `./` prefix needed for bind mounts. Apply `dir` to a file path to mount its parent directory. Output path templates receive only non-secret parameters. Preset templates receive no environment variables.

Dry-run shows the file changes and redacts existing text on changed lines. When a preset uses a secret parameter, dry-run redacts its generated content too. Use Compose environment references for credentials when possible. A literal secret supplied with `--set` is part of the command invocation and can be visible in shell history or the process list.

Rendering errors identify the source file or the `files.<key>.path` field in the manifest. When available, the line number is relative to that template. Diagnostics omit template expressions and parameter values.

RDT serializes its own writes with a project lock. Apply writes artifacts first and publishes Compose last. It rolls back files and directories created by the current invocation if a write fails. A killed process can leave its artifacts and lock behind. Inspect the project before removing a stale `.rdt-add.lock` directory. When editing Compose externally, wait for the command to finish.

## Add a preset interactively

```sh
./bin/rdt wizard redis
./bin/rdt wizard example-web --preset-dir ./examples/presets -f example.yaml
./bin/rdt wizard redis --base compose.yaml -f compose.dev.yaml
```

The wizard prompts for parameters in alphabetical order using the selected manifest's types, defaults and integer bounds. Press Enter to keep a default. An optional parameter with no default uses its type's zero value. Use a JSON-quoted string such as `""` to explicitly supply an empty string. A terminal hides input for secret parameters, and the preview applies the same redaction as `rdt add --dry-run`.

Review the planned file changes and enter `y` or `yes` to apply them. Any other confirmation, end of input or Ctrl+C at a terminal prompt cancels. Scripts can use `rdt --json add --params-stdin`.

## Check a Compose project

```sh
./bin/rdt compose check -f compose.yaml -f compose.dev.yaml --env-file .env.dev
./bin/rdt --json compose check -f compose.yaml -f compose.dev.yaml --env-file .env.dev
```

Supply one or more local Compose files in merge order. The optional `--env-file` is passed to Docker Compose for interpolation. Without that flag, Compose uses its usual environment lookup. The check runs `docker compose config --quiet`. It reads the project and works without a running Docker daemon.

RDT treats unset variable warnings as failures, including warnings from older generated files that Compose would otherwise accept. Defaults in expressions such as `${PORT:-8080}` still work. New Postgres presets declare `POSTGRES_USER`, `POSTGRES_PASSWORD` and `POSTGRES_DB` as required at Compose time. The check reports the missing names Compose identifies, which can stop after the first required-variable error. Neither the resolved model nor raw Compose diagnostics are returned.

For a recognized `depends_on` error, RDT explains the problem using the field path `services.<service>.depends_on`. Other invalid configurations can receive a generic error.

## Remove a service

```sh
./bin/rdt remove cache -f compose.yaml --dry-run
./bin/rdt remove cache -f compose.yaml
./bin/rdt --json remove cache --base compose.yaml -f compose.dev.yaml --dry-run
```

`remove` deletes an explicit service entry from the selected Compose file. The base path provides context when the selected file is an override. A service defined in the base can still be present after removing its override entry. With a single file, the reported model covers that file. With a base and an override, it covers those two inputs.

The preview redacts existing text and reports services whose direct `depends_on` declarations still reference the selected service. Apply changes only the selected Compose file. Dependency declarations, generated files, environment files, named volume declarations, containers and data stay in place. The command rejects layouts it cannot safely edit, including top-level Compose includes and service anchors that other entries use.

## CLI API for scripts

Put the global `--json` flag before the command to receive one JSON document on stdout.

```sh
./bin/rdt --json preset list
./bin/rdt --json preset show nginx-proxy
./bin/rdt --json preset validate postgres --set port=5433
./bin/rdt --json add nginx-proxy -f compose.yaml --set config_dir=./proxy --dry-run
./bin/rdt --json compose override app --base compose.yaml -f compose.dev.yaml --clear-ports
```

Supply preset overrides to `add` or `preset validate` through stdin with `--params-stdin`.

```sh
printf '%s\n' '{"port":8187,"config_dir":"./proxy"}' |
  ./bin/rdt --json add nginx-proxy -f compose.yaml --params-stdin --dry-run
printf '%s\n' '{"port":6380,"publish":true}' |
  ./bin/rdt --json preset validate redis --params-stdin
```

Stdin accepts one UTF-8 JSON object up to 64 KiB, including whitespace. Use native JSON strings, booleans and signed 64-bit integers written without fractions or exponents. Duplicate keys, trailing JSON and extra fields are errors. Each command accepts one parameter source, selected with `--params-stdin` or `--set`. Both sources use the preset manifest to validate types, defaults and bounds.

Values read from stdin stay out of process arguments. Mark secrets with `secret: true` so previews are redacted. A template can still write a supplied value to project files. Use Compose environment references for service credentials.

Responses have `schema_version: 1` and an `ok` boolean. Successful calls have a `result` object.

| Command | Result fields |
| --- | --- |
| `preset list` | `presets` is an alphabetical array of IDs. |
| `preset show` | `preset` and `parameters`. Each parameter has `name`, `type`, `required`, `secret`, and `has_default`. Public declared defaults have a typed `default`. Public integer bounds appear as `min` and `max` when declared. |
| `preset validate` | `preset` and `valid: true`. |
| `compose check` | `valid` is true on success and false on a failed check. Missing-variable errors add a sorted `missing_variables` array. |
| `add`, `compose override` | `status` is `planned` or `applied`. `project_dir` is the cleaned parent of the provided output path. A relative path uses the command's working directory. Each entry in `files` has a project-relative `path` and an `action` of `create` or `update`. A plan also includes the redacted `diff`. |
| `remove` | The usual mutation fields plus `service`, `scope` (`compose` or `override`), `service_present` in the resulting supplied model, and a sorted `dependents` array. |
| `--help` | `usage` contains the CLI help text. |

Failures have `ok: false` and an `error` with a stable `code` and a human-readable `message`. Exit status is 0 for success, 2 for invalid arguments and 1 for other failures in JSON mode. Callers should branch on the code and use the message for display.

| Error code | Meaning |
| --- | --- |
| `invalid_arguments` | The command, flags, or argument combination is invalid. |
| `catalog_error` | The preset catalog could not be opened or read. |
| `preset_error` | Preset lookup, inspection, rendering or validation failed. |
| `project_error` | The Compose project could not be read or the requested change could not be planned. This includes conflicts found before writing. |
| `apply_error` | The transaction failed while acquiring the lock, writing, or cleaning up. Inspect the project before retrying. If Compose was committed and lock cleanup failed, the failure also includes `result.status: "applied"`. |
| `compose_unavailable` | The Docker Compose CLI is unavailable. |
| `invalid_compose` | Compose rejected the model or an input file is unavailable. |
| `missing_variables` | Compose reports unresolved interpolation variables. |
| `compose_check_failed` | The check timed out or Compose could not run. |
| `operation_error` | An uncategorized command failure. |

Use `--dry-run` to preview a mutation without writing. Its diff redacts existing text on changed lines and hides rendered values for secret-bearing presets. JSON responses use the same redaction rules as text output.

## Use the MCP adapter

Build the optional stdio executable with `make build-mcp`. Configure your MCP client to launch it with an absolute executable path.

```json
{
  "mcpServers": {
    "rdt": {
      "command": "/absolute/path/to/RDT-go/bin/rdt-mcp",
      "args": ["--project-dir", "/absolute/path/to/compose-project"]
    }
  }
}
```

The project directory defaults to the process working directory. Add `--preset-dir /absolute/path/to/catalog` to select a local catalog for the session. The embedded catalog is used by default. The regular `rdt` binary stays independent of the MCP SDK.

| Tool | Arguments | Result |
| --- | --- | --- |
| `preset_list` | None | Sorted IDs from the selected catalog |
| `preset_show` | `preset` | Manifest parameter types, constraints and non-secret defaults |
| `preset_validate` | `preset`, optional `params` | Validation and rendering in memory |
| `add_preview` | `preset`, optional `params`, `compose_file` and `base_file` | Planned file changes and a redacted diff |
| `remove_preview` | `service`, optional `compose_file` and `base_file` | Redacted removal diff, direct dependents and service presence after removal |

Pass overrides as a JSON object in `params`, for example `{"preset":"redis","params":{"port":6380,"publish":true}}`. The manifest validates field names, types and bounds. JSON parameter objects are limited to 64 KiB.

Pass Compose file names relative to the configured project directory. Launch the server with the subproject directory to preview a nested Compose project. The default `compose_file` is `compose.yaml`. For an override preview, supply both `base_file` and `compose_file`. All tools are read-only and use the same preset validation and preview redaction as the CLI. Keep actual credentials in environment variables referenced by Compose. MCP clients can log submitted tool arguments.

For example, call `remove_preview` with `{"service":"cache","base_file":"compose.yaml","compose_file":"compose.dev.yaml"}`. The diff covers the override entry. Check `service_present` before concluding the service disappears from the supplied model. `dependents` lists services whose direct `depends_on` declarations still reference it.

## Use the local gRPC API

Build the optional local preview server with `make build-grpc` and launch it for one Compose project.

```sh
./bin/rdt-grpc --project-dir /absolute/path/to/compose-project --listen 127.0.0.1:8080
```

The server prints its loopback endpoint. Omitting `--listen` selects an available port. Use `--preset-dir` to select a local catalog. The project directory defaults to the process working directory.

Generate client bindings from the [v1 Protobuf contract](api/rdt/v1/rdt.proto). It provides `ListPresets`, `DescribePreset`, `ValidatePreset`, `PreviewAdd`, and `PreviewRemove`. These methods use the same read-only catalog, validation, and Compose preview operations as the CLI. Compose arguments are file names in the configured project directory. Supply both `compose_file` and `base_file` to preview an override.

Parameter keys come from the selected preset manifest. The Protobuf `oneof` carries a string, boolean, or signed 64-bit integer. The manifest checks each value. The [C# example](experiments/grpc-dotnet/README.md) runs preset discovery and preview with generated client bindings.

## Publish a release

Add release notes at `docs/releases/vMAJOR.MINOR.PATCH.md` and merge them into `main`. Tag the release commit and push the tag to GitHub. The following commands publish `v0.1.0` from its release commit.

```sh
git tag -a v0.1.0 -m "RDT v0.1.0"
git push origin v0.1.0
```

GitHub Actions runs `make check`, builds the archives, verifies their checksums, and publishes them with the version's release notes in [GitHub Releases](https://github.com/Locker-Room-Tools/RDT-GO/releases).

To package the same version locally, choose a new output directory.

```sh
sh scripts/package-release.sh v0.1.0 dist/v0.1.0
```

The script creates archives for Linux, macOS and Windows on amd64 and arm64. Each contains `rdt`, `rdt-mcp`, `rdt-grpc`, the gRPC contract, the license, release notes and third-party notices. Use `SHA256SUMS` to verify the archives. The binaries report the archive version with `--version`.

## Verify locally

```sh
make check
npx --yes --package=@fission-ai/openspec@2.3.0 openspec validate bootstrap-go-preset-engine --strict
```

The gate checks gofmt, go vet, Staticcheck, race-enabled tests, at least 80% statement coverage excluding generated Protobuf bindings, and reachable Go vulnerabilities via govulncheck. The smoke test runs the compiled CLI with an empty environment and validates generated files when Docker Compose is installed. Developer checks can download tools and vulnerability data. The executable does not download tools at runtime.

`make smoke` uses the compiled CLI with an empty `PATH` to generate the full catalog. When the Docker Compose CLI is available, the test also validates the generated files. `make mcp-smoke` exercises the compiled MCP adapter over stdio with a temporary local catalog and project. `make grpc-smoke` exercises the compiled gRPC server using a generated Go client over loopback. `make check` runs all three smoke tests.

Pull requests, pushes to `dev` and `main`, and release tags run this gate on Ubuntu through GitHub Actions. CI installs and verifies the Docker Compose version pinned in `.github/workflows/ci.yml`. Run `RDT_REQUIRE_COMPOSE=1 make check` locally to require the Compose validation steps.

`make runtime-test` starts isolated Docker Compose projects and removes their containers and volumes after testing. The suite exercises Postgres, Redis, Prometheus, RabbitMQ, the Caddy and WireMock pair, MySQL and Core NATS with JetStream. It also checks the Nginx and Apache sites, SPA routing through Traefik, a MariaDB application query, and persistence across Kafka and Valkey restarts. Docker may pull the images. Use `RDT_TEST_<SERVICE>_IMAGE` to select an image or mirror. For example, set `RDT_TEST_APACHE_PHP_IMAGE` for `apache-php`. The proxy and local example share `RDT_TEST_NGINX_IMAGE`.

Run the additional catalog smoke tests sequentially with `./scripts/runtime-remaining.sh`. Pass preset IDs to rerun selected cases. Each test starts its required dependency in an isolated Compose project, binds HTTP probes to a temporary loopback port, and removes its containers and volumes before continuing. The script prints the location of its TSV summary and per-preset logs. It accepts the same `RDT_TEST_<SERVICE>_IMAGE` overrides as the runtime suite. Set `MSSQL_ACCEPT_EULA=Y` and `SEQ_ACCEPT_EULA=Y` only after accepting the respective licenses. The SQL Server and Oracle XE cases request Linux amd64, which may require emulation on an ARM64 Docker host.

To run the Linux executable in a scratch container with networking disabled, use the commands below on an arm64 Docker host. Set `GOARCH=amd64` for an x86-64 Docker host.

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

## License

[MIT](LICENSE).
