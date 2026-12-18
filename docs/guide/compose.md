---
title: Compose workflows
---

# Compose workflows

[Documentation home](../index.md)

## Add a service

Preview the generated files, then apply the same command to write them.

```sh
rdt add redis -f compose.yaml --dry-run
rdt add redis -f compose.yaml
```

In the current directory, add, remove, the wizard and the terminal UI look for `compose.yaml`, `compose.yml`, `docker-compose.yaml` and `docker-compose.yml`. A single match becomes the target. With multiple matches, select one explicitly. In an empty directory the first add creates `compose.yaml`. Then run `rdt compose env -f compose.yaml` to review environment settings. This covers starting a project with a service. There is no separate empty-project initializer. With `-f`, the file's parent directory must exist and becomes the project root. RDT adds entries to existing YAML mappings, and refuses to overwrite a service, shared Compose resource, or generated artifact. Symlinks in artifact paths and a symlink at the Compose file are refused.

Use `rdt add redis --container-name local-cache --dry-run` to preview an explicit container name. When the flag is omitted, the preset keeps its existing behavior. Compose limits services with an explicit name to one container. [Docker Compose container name](https://docs.docker.com/reference/compose-file/services/#container_name)

Use `rdt add redis --cpus 0.5 --memory 512m --dry-run` to preview CPU and memory limits. Either flag can be used on its own. Supply a positive decimal core count for `--cpus` and a positive whole number of bytes or a Compose size such as `512m` or `1gb` for `--memory`. [Docker Compose container settings](https://docs.docker.com/reference/compose-file/container-spec/#cpus)

For presets with an enabled healthcheck, use `rdt add redis --healthcheck-interval 10s --healthcheck-timeout 4s --dry-run`. You can also set `--healthcheck-start-period`, `--healthcheck-start-interval`, and `--healthcheck-retries`. Omitted flags preserve the preset values and the probe command stays in place. Durations use values such as `10s` or `1m30s`. Nonzero durations must be at least `1ms`, and retries take a nonnegative integer. The start interval requires Docker Engine 25.0 or later. [Compose healthcheck](https://docs.docker.com/reference/compose-file/workload-spec/#healthcheck), [Dockerfile HEALTHCHECK](https://docs.docker.com/reference/dockerfile/#healthcheck)

For supported presets, omit the data mount flags to keep the preset's named volume. Use `--data-volume <key>` to select a Compose volume by its top-level key. RDT reuses the declaration from the selected Compose files, including external volumes and base plus override definitions. If the key is new, RDT adds an empty volume definition. Use `--data-bind <path>` to mount a host directory instead.

```sh
rdt add redis --data-volume cache-data --dry-run
rdt add postgres --base compose.yaml -f compose.dev.yaml --data-bind './db data' --dry-run
```

The configurable presets are PostgreSQL, Redis, MySQL, MariaDB, MongoDB, Valkey, SQL Server, Oracle, Cassandra, Elasticsearch, OpenSearch, Kafka, Grafana, Seq, InfluxDB, ZooKeeper, Prometheus and RabbitMQ. InfluxDB changes only `/var/lib/influxdb2`, ZooKeeper only `/data`, Prometheus only `/prometheus` and RabbitMQ only `/var/lib/rabbitmq`. Other configuration and log mounts stay in place.

Compose resolves relative bind paths from the project directory. Use an absolute path for the host platform or a relative path such as `./db data`. Quote paths with spaces or shell metacharacters. The diff shows the Compose YAML, where a literal dollar sign appears as `$$`. Redis keeps `/data` and PostgreSQL keeps `/var/lib/postgresql/data` as their container targets. RDT writes the Compose files and leaves existing data and host directories alone.

For one-off generation, use [`--no-history`](history.md#generate-without-history) to skip SQLite and undo.

## Add several presets together

List preset IDs before the flags. A dry run prints one diff covering the Compose file and all companion files. If any preset renders a secret parameter, the preview redacts the generated contents. Apply writes the batch under the project lock and rolls back newly created files if it fails before publishing Compose.

```sh
rdt add redis postgres --dry-run
rdt add redis postgres
rdt --json add redis postgres -f compose.yaml --dry-run
```

Batch commands use each preset's default parameters. Use `--preset-dir` to select one local catalog for the batch, and `--base` with `-f` to write to an override. The `--show-launch-command` flag works for the batch. Flags that configure an individual preset, such as `--set`, `--params-stdin`, `--network`, or `--data-volume`, require a single preset.

RDT checks for conflicting service names, resource keys, and companion paths before writing. It compares fixed TCP and UDP host port bindings within the batch and against literal bindings it can resolve from the selected Compose files.

Use `rdt add postgres --auto-port --dry-run` to preview a different host port when the preset's default is occupied. The wizard and terminal UI offer a verified alternate, manual entry, or disabling publication where the preset supports it. Canceling leaves the project untouched. `--auto-port` works with single presets, multiple presets, and bundles. An explicit `port` supplied with `--set`, `--params-stdin`, or bundle parameters is kept, and a known conflict for that port is reported as an error. Add behavior without the flag stays the same.

Port selection supports built-in presets with one fixed TCP or UDP publication controlled by the `port` parameter. Local catalogs, ranges, dynamic publications, and configurations such as Caddy with a domain or Traefik HTTPS are outside port selection. RDT checks literal reservations in the selected Compose files and earlier presets in the batch. It searches up to 100 ports on either side within the preset's bounds, preserving the bind address, protocol, and container port. Remote or unconfirmed Docker contexts skip machine probes and provide no verified alternate. A manual port can still be checked against project reservations.

Previews and apply results show the selected mapping and any changed or disabled publication. RDT repeats local probes before applying and stops if a verified port becomes unavailable. These probes release each port immediately. Docker can still encounter a conflict at startup.

## Read the result of an add

In a terminal at least 80 columns wide, `rdt --help` shows the RDT Go mark and a dry-run example alongside the full command reference. Set `NO_COLOR=1` or redirect output for plain help.

Run `rdt add --help` for the different ways to generate a project. Use a more specific command such as `rdt preset validate -h` to see just its syntax and examples. If you mistype a preset ID or a `--set` key, RDT can suggest a close match. It leaves the original command unchanged.

In an empty directory, run `rdt add postgres redis` in a terminal. The summary shows which presets were added, which files changed and what to do next.

```text
Added postgres, redis
Created "compose.yaml"
Required environment variables
  POSTGRES_DB
  POSTGRES_PASSWORD
  POSTGRES_USER
Next step
  rdt compose env -f 'compose.yaml' --write-example
```

The list covers the selected Compose files, including a base file if supplied. It shows required names even if you have already set them. Run the suggested command to prepare an example file. RDT never runs that command automatically.

When the files require no variables, the suggested next step checks the generated Compose configuration. The summary only appears when standard output is a terminal. Redirection, `--json`, `--dry-run` and `--show-launch-command` keep their existing output formats.

## Start the Compose project

Ask for launch commands when applying an addition.

```sh
rdt add redis --show-launch-command
```

Copy either printed command into the same working directory. The first runs in the foreground and streams logs. The second uses `up -d` to leave the services running in the background. RDT prints the selected Compose files in merge order and leaves environment-file discovery to Docker Compose. The commands use POSIX shell quoting on macOS and Linux and PowerShell quoting on Windows.

## Add to a Compose override

```sh
rdt add redis --base compose.yaml -f compose.dev.yaml --dry-run
rdt add redis --base compose.yaml -f compose.dev.yaml
docker compose -f compose.yaml -f compose.dev.yaml config --quiet
```

`--base` takes an existing regular file and requires an explicit `-f` override path in the same directory. RDT checks both files for service and resource-name conflicts and writes only the override and any generated artifacts. Keep the base first when invoking Compose so that relative paths resolve against the project directory.

Compose files using top-level `include` need a separate workflow because they can introduce service and resource names from other files.

## Wait for existing services at startup

Repeat `--depends-on` to select services from the supplied Compose files. A bare service name waits for the service to start. Add `=service_healthy` to wait for an enabled healthcheck declared in Compose.

```sh
rdt add redis --base compose.yaml -f compose.dev.yaml \
  --depends-on broker --depends-on db=service_healthy --dry-run
```

The preview shows the added service's `depends_on` entries. The dependency services keep their existing definitions. Use literal dependency names in Compose files without `include` or `extends`.

## Override an existing service

For a service named `app` in the base file:

```sh
rdt compose override app --base compose.yaml -f compose.prod.yaml \
  --image nginx:alpine --clear-ports --dry-run
rdt compose override app --base compose.yaml -f compose.prod.yaml \
  --image nginx:alpine --clear-ports
docker compose -f compose.yaml -f compose.prod.yaml config --quiet
```

Supply either or both options. `--image` writes a literal image reference. Choose an image compatible with the service's configuration and data volumes. `--clear-ports` emits `ports: !reset []` so Compose removes published ports even when the base declares them. RDT preserves other fields already present in the override and reports a conflict by default if it already defines a requested field.

Use `--replace` to update explicitly defined fields for the selected service. RDT refuses fields inherited through a YAML merge or shared through an alias. Preview the update with `--dry-run` and rerun without it to apply.

```sh
rdt compose override app --base compose.yaml -f compose.prod.yaml \
  --image nginx:stable-alpine --replace --dry-run
```

## Preview image tag updates

```sh
rdt compose image-updates -f compose.yaml
rdt --json compose image-updates -f compose.yaml
```

The check reads literal image references from one Compose file and retrieves tag metadata. It leaves environment variables, includes, and external service definitions unresolved. Each proposal includes an `rdt compose override --dry-run` command that previews the diff for a separate `.image-updates.yaml` override path.

Automatic lookups cover a local allowlist of 25 public Docker Official Images, including NGINX, PostgreSQL, Redis, MySQL, and MariaDB. Direct anonymous HTTPS requests send only those public repository names to Docker Hub. The command reports a reason when it skips an unsupported registry or repository, a digest pin, or an ambiguous tag such as `latest`, a major-only tag, a prerelease, or a variant suffix. It compares numeric tags at the same precision (`major.minor` or `major.minor.patch`), preserves an optional `v` prefix, and stays within the current major version.

The check reads up to three pages per repository and 18 pages in total, with a 12-second network deadline. A bounded search can miss tags. If Docker Hub rate limits the check, RDT stops making requests and reports the affected lookups. JSON reports a status and any applicable reason for each service.

Review the suggested diff and the upstream release notes before applying an override. For stateful services, verify compatibility with the data on disk and plan for any migration, backup, and rollback.

## Pin or refresh an image digest

Inspect one Compose file offline, then explicitly resolve a service's current tag and review the reported `current_image`, `platform`, `proposed_image`, and `resolved_digest`.

```sh
rdt compose image-digests -f compose.yaml
rdt --json compose image-digests -f compose.yaml --service app --resolve
```

Resolution currently covers explicitly tagged images in the public Docker Official Images allowlist used by `image-updates`. An existing `image:tag@sha256:…` pin keeps its tag as the source for refreshes. The preview reports when the tag still points to the current digest. A digest-only reference stays pinned and has no refresh tag. References with omitted tags, unsupported registries, interpolation, build or extends fields, and shared YAML are skipped with a reason. RDT reads the selected file alone. Use the file that declares the effective image and platform when running Compose with overrides.

With no `platform`, RDT pins the OCI image index or Docker manifest list digest when present. Compose can still select a platform from that immutable index. A tag that resolves directly to a single image manifest uses that manifest's digest. With a literal `platform: linux/architecture[/variant]`, RDT pins the one matching image manifest in the index. Missing or ambiguous matches and standalone manifests with an unverifiable platform are skipped. [Docker Registry API](https://docs.docker.com/reference/api/registry/latest/) · [OCI image index](https://github.com/opencontainers/image-spec/blob/main/image-index.md)

The explicit online preview makes anonymous HTTPS requests to Docker Hub for token and manifest metadata. It sends supported public repository names and their literal tags. It uses no local Docker credentials and downloads no image layers. Resolution has a 12-second deadline and an 18-request limit, including token requests. Failed lookups produce a reason and leave the Compose file untouched.

For a service owned by a [managed bundle](bundles.md), copy the reviewed `proposed_image` to the bundle image parameter and review the plan with `--diff`. A direct digest edit would invalidate the ownership baseline, so RDT refuses that write.

For other services, apply the exact reviewed digest by copying the reported values. In this example `reviewed_digest` holds the `sha256:…` string from `resolved_digest`.

```sh
rdt compose image-digests -f compose.yaml --service app \
  --expect-image 'nginx:1.28' --expect-platform 'linux/arm64' --apply "$reviewed_digest"
```

Omit `--expect-platform` if the service has no platform field. For a refresh, pass the full current `tag@sha256:…` reference to `--expect-image`. Apply runs offline, verifies the reviewed image and platform, and writes just the selected service's image field through RDT's standard project transaction. Repeating the same apply leaves the file and history unchanged.

Before applying, save the previous `current_image` or keep the Compose file under version control. To roll back, restore that exact image value in the selected service and review the file diff. For a refresh, you can also run the offline apply command with the current pin as `--expect-image` and the previous digest as `--apply`. The write appears as `compose_image_digest` in `rdt history -f compose.yaml`. `rdt undo` supports preset additions.

## Add a preset interactively

Run `rdt` from your project directory in a terminal to open the preset catalog and see the Compose target. Use the arrow keys to select a preset and press Enter to open it. Press Ctrl+O in the catalog to select a local preset directory. Submit a blank directory to return to the built-in catalog.

Set `RDT_VIM_KEYS=1` before running `rdt` to use `h`, `j`, `k`, and `l` like the arrow keys in lists and scrollable views. In search and form fields, these keys enter text as usual.

Use Tab and Shift+Tab to move between form controls and Space to toggle a checkbox. Open **Compose files** to choose a write target. Leave **Write to** blank for automatic selection. For a base and override, enter an existing **Base** and an explicit override in **Write to**. Both files must be in the same directory. RDT uses the base to check for conflicts and writes Compose changes to the override.

Select **Preview** to review the changes. The form and preview show the absolute path of the Compose write target. Esc returns to the filled form for edits. Focus **Apply** with Tab and press Enter to write the files. After a successful apply, the catalog shows the result and keeps the selected Compose files for the next preset. If the apply fails before committing Compose, the form keeps your input so you can build a fresh preview. If Compose was written and a cleanup error occurred, review the project before building another preview.

Press **F3** on the parameter form or enter **a** at the wizard confirmation prompt to edit CPU, memory, container name, enabled healthcheck timings and startup dependencies. Leave a field blank to reset it. Choose `service_started` or, for a service with a supported enabled probe, `service_healthy`. Preview the resulting diff before applying.

For presets with configurable storage, open **Data mount** to choose the preset default, a named volume or a bind mount. The wizard asks for the same choice after the parameters and any network prompt. Press Enter at the wizard's data mount prompt to keep the preset default.

Press F2 on **Parameters** or **Preview** to inspect the full Compose write path in double quotes, with backslashes and control characters escaped. Use the up and down arrow keys to scroll and press Esc to return to the same screen and control.

For line-by-line prompts, use `rdt wizard`. After adding PostgreSQL, MySQL, MariaDB or MongoDB, the wizard can suggest a matching admin UI if it can discover the database on the selected network. Run the suggested wizard separately with the same Compose files and network to preview the UI. The hint adds no services or credentials.

```sh
rdt wizard redis
rdt wizard example-web --preset-dir ./examples/presets -f example.yaml
rdt wizard redis --base compose.yaml -f compose.dev.yaml
```

The wizard prompts for parameters in alphabetical order using the selected manifest's types, defaults and integer bounds. Press Enter to keep a default. An optional parameter with no default uses its type's zero value. Use a JSON-quoted string such as `""` to explicitly supply an empty string. A terminal hides input for secret parameters, and the preview applies the same redaction as `rdt add --dry-run`.

Review the planned file changes and enter `y` or `yes` to apply them. Any other confirmation, end of input or Ctrl+C at a terminal prompt cancels. Scripts can use `rdt --json add --params-stdin`.

Some presets show configuration steps in the CLI and terminal UI after a successful add. Follow those steps before starting the generated services.

## Prepare project environment variables

```sh
rdt compose env -f compose.yaml -f compose.dev.yaml
rdt compose env -f compose.yaml -f compose.dev.yaml --write-example
rdt compose env -f compose.yaml -f compose.dev.yaml --generate POSTGRES_PASSWORD
```

The first command lists variables that need a value when the environment is unset. It reads the supplied Compose files, including fallback expressions used when a variable is unset. Pass files referenced by `include` or `extends` explicitly to scan their variables. Escaped dollar signs such as `$${TOKEN}` leave the variable for the container. [Compose interpolation](https://docs.docker.com/reference/compose-file/interpolation/)

`--write-example` appends missing `NAME=` placeholders to `.env.example` beside the first Compose file and keeps existing entries. Use `--generate NAME` for each required variable that should receive a random credential in `.env`. Existing file entries and values exported in the shell take precedence. RDT reports names only, and `rdt --json compose env` reports the same information as structured output.

## Check a Compose project

```sh
rdt compose check -f compose.yaml -f compose.dev.yaml --env-file .env.dev
rdt --json compose check -f compose.yaml -f compose.dev.yaml --env-file .env.dev
```

Supply one or more local Compose files in merge order. The optional `--env-file` is passed to Docker Compose for interpolation. Without that flag, Compose uses its usual environment lookup. The check runs `docker compose config --quiet`. It reads the project and works without a running Docker daemon.

RDT treats unset variable warnings as failures, including warnings from older generated files that Compose would otherwise accept. Defaults in expressions such as `${PORT:-8080}` still work. New Postgres presets declare `POSTGRES_USER`, `POSTGRES_PASSWORD` and `POSTGRES_DB` as required at Compose time. The check reports the missing names Compose identifies, which can stop after the first required-variable error. Neither the resolved model nor raw Compose diagnostics are returned.

For a recognized `depends_on` error, RDT explains the problem using the field path `services.<service>.depends_on`. Other invalid configurations can receive a generic error.

## Lint Compose source without Docker

```sh
rdt compose lint -f compose.yaml
rdt --json compose lint -f compose.yaml
```

Lint checks a single standalone Compose file for references to undeclared `depends_on` services, including optional dependencies, as well as dependency cycles, undeclared networks and named volumes, and overlapping fixed TCP or UDP publications. It recognizes the implicit `default` network, anonymous volumes, and bind mounts. An explicit or implicit `latest` image tag produces a warning. A missing Compose healthcheck produces a `note` because the image may provide one. It becomes a warning if a dependency waits for `service_healthy`. A disabled or incomplete probe still produces a warning. Use a probe only when its command is available in the image and tests readiness for the selected configuration.

Findings identify the file, line, and column. Port overlaps include the location of the earlier publication. Both output formats omit Compose values and parser messages. Errors produce a nonzero exit status. Warnings, including skipped checks, allow the command to succeed.

When you supply multiple `-f` files, lint checks their YAML syntax and reports that Compose merging was skipped. It reports skipped checks for included projects, override tags, inherited services, reused YAML anchor names, and settings that require interpolation or YAML alias or merge resolution. It skips implicit dependencies such as links and cycle checks on dependencies involving services with profiles. It also skips port overlap checks for services with profiles or custom networking and for published ranges from which Docker chooses a port. Use `rdt compose check` for full project validation and `rdt compose diagnose` for runtime checks.

### Publish lint findings to GitHub Code Scanning

Run `rdt compose lint -f compose.yaml --format sarif > rdt.sarif` from the checkout root. The report uses SARIF 2.1.0, stable lint codes and relative URI locations. Paths outside the working directory and parent segments are rejected. Use `--json` separately. Errors still return status 1 and warnings still succeed.

This example builds RDT from a separate checkout. Select a revision containing SARIF support and pin it to a reviewed commit in your workflow. Enable code scanning for the repository.

```yaml
name: Compose lint
on: [push]
permissions:
  contents: read
  security-events: write
  actions: read
jobs:
  lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v6
      - uses: actions/checkout@v6
        with:
          repository: Locker-Room-Tools/RDT-GO
          path: .rdt-source
      - uses: actions/setup-go@v7
        with:
          go-version-file: .rdt-source/go.mod
          cache-dependency-path: .rdt-source/go.sum
      - run: go -C .rdt-source build -o "$RUNNER_TEMP/rdt" ./cmd/rdt
      - id: lint
        run: '"$RUNNER_TEMP/rdt" compose lint -f compose.yaml --format sarif > rdt.sarif'
      - uses: github/codeql-action/upload-sarif@v4
        if: ${{ !cancelled() && (steps.lint.outcome == 'success' || steps.lint.outcome == 'failure') }}
        with:
          sarif_file: rdt.sarif
          category: rdt-compose
```

See [GitHub's SARIF upload guide](https://docs.github.com/en/code-security/code-scanning/integrating-with-code-scanning/uploading-a-sarif-file-to-github) for permissions and repository requirements.

## Show service dependencies

```sh
rdt compose graph -f compose.yaml
rdt compose graph -f compose.yaml -f compose.dev.yaml --format mermaid
rdt --json compose graph -f compose.yaml -f compose.dev.yaml
```

Arrows point from each service to the services listed in its `depends_on`.
The graph includes services without dependencies and marks referenced services
missing from the supplied files. It preserves cycles so you can see which
services depend on one another.

Pass one Compose file or a base and override from the same directory, in merge
order. RDT rejects `include`, `extends`, and unsafe file references. It reads
the selected files without resolving environment variables, invoking Docker,
or writing project files.

The default output is text. Use `--format mermaid` for Mermaid source, or
global `--json` for sorted `nodes` and `edges` arrays. Nodes have a `name` and
`missing` flag. Edges have `from` and `to` service names.

## Diagnose readiness before starting Compose

```sh
rdt compose diagnose -f compose.yaml -f compose.dev.yaml --env-file .env
rdt --json compose diagnose -f compose.yaml -f compose.dev.yaml --env-file .env
```

Diagnostics report Docker daemon reachability, overlapping fixed published ports in the resolved project, occupied host ports, and missing or inaccessible local bind sources. Each check reports `passed`, `failed`, or `skipped`. Failed checks produce a nonzero exit status. Docker reachability is checked even when the Compose model is unavailable. Use `rdt compose check` for interpolation and validation details.

Host port probes apply to fixed TCP and UDP publications with a local Docker socket. They briefly bind and release the requested ports. Published ranges from which Docker chooses a port and automatic assignments are marked as skipped. Bind sources are checked on the current machine. Findings identify service entries by position and omit resolved values, paths, and raw Docker diagnostics. [Docker Compose configuration](https://docs.docker.com/reference/cli/docker/compose/config/)

## Check running services and published ports

```sh
rdt compose status -f compose.yaml
rdt --json compose status -f compose.yaml -f compose.dev.yaml --project-name demo
```

Pass the local Compose files in the same order used to deploy the project. Set
`--project-name` if you deployed with a project name override. Otherwise,
Compose uses its usual project selection, including `COMPOSE_PROJECT_NAME`
and the top-level `name` field. Set `COMPOSE_PROFILES` to match any active
profiles used for deployment. [Compose project name precedence](https://docs.docker.com/compose/how-tos/project-name/)

The snapshot lists each selected service and its containers. An `absent`
service has no containers. A `stopped` service has only created, exited, or
dead containers. A `mixed` service has containers in different states. Each
container reports its own state, health, and published host bindings, so
replicas can show different health or port assignments. Health is `none`
when Docker has no health status for the container.

The status check uses read-only queries against a local Docker socket or
Windows named pipe. It exits 0 when it can report the snapshot, including
when services are absent, stopped, or unhealthy. It exits 1 when it cannot
report status, such as when Docker is unavailable or the context points to a
remote daemon. Invalid arguments exit 2 in JSON mode and 1 in text mode.

## Remove a service

In the terminal UI, press Ctrl+R in the preset catalog to list service entries in the current Compose write target. Press F3 to choose a different target and an optional base. Select a service and press Enter to review the diff and any dependent services. Press Esc to cancel or use Tab to focus **Remove** and press Enter to confirm.

```sh
rdt remove cache -f compose.yaml --dry-run
rdt remove cache -f compose.yaml
rdt --json remove cache --base compose.yaml -f compose.dev.yaml --dry-run
```

`remove` deletes an explicit service entry from the selected Compose file. The base path provides context when the selected file is an override. A service defined in the base can still be present after removing its override entry. With a single file, the reported model covers that file. With a base and an override, it covers those two inputs.

The preview redacts existing text and reports services whose direct `depends_on` declarations still reference the selected service. Apply changes only the selected Compose file. Dependency declarations, generated files, environment files, named volume declarations, containers and data stay in place. The command rejects layouts it cannot safely edit, including top-level Compose includes and service anchors that other entries use.

After a successful removal that leaves the service absent from the supplied model, the text output suggests running [`rdt compose cleanup-preview`](#preview-cleanup-after-removing-a-service) with every project Compose file in merge order to review cleanup candidates.

## Preview cleanup after removing a service

```sh
rdt compose cleanup-preview -f compose.yaml -f compose.dev.yaml
rdt --json compose cleanup-preview -f compose.yaml -f compose.dev.yaml
```

Supply every Compose file used by the project, in merge order. The selected files must be in the same project directory. Review the reported files and variable names before making any manual changes. The command keeps files, environment entries and volumes in place.

RDT records generated companion files and entries added by `rdt compose env` in the project's `.rdt-cleanup/` directory during successful writes. Keep this directory with the project to enable future previews. Existing and untracked files stay outside the preview. An earlier edit to an environment file can make later entries in that file ineligible. Includes, extends and dynamic Compose paths prevent RDT from verifying references and cause the preview to stop. The preview checks the supplied Compose files. Review any uses from scripts or other projects yourself.

## File writes and recovery

RDT serializes its own writes with a project lock. Apply writes artifacts first and publishes Compose last. It rolls back files and directories created by the current invocation if a write fails. A killed process can leave its artifacts and lock behind. Inspect the project before removing a stale `.rdt-add.lock` directory. When editing Compose externally, wait for the command to finish.

Use [project history](history.md) to check which add, remove, override, and environment writes completed.

## Use an existing Python-era project

Keep the `docker-compose.yml` created by Python RDT. From the project directory, select it explicitly and preview the changes.

```sh
rdt add redis -f docker-compose.yml --dry-run
```

Review the diff, then run the same command without `--dry-run` when you are ready to write.

```sh
rdt add redis -f docker-compose.yml
```

In the terminal UI, open a preset and select **Compose files**. Enter `docker-compose.yml` in **Write to**, leave **Base (optional)** blank, and select **Save**. Select **Preview**, verify the write path and review the diff, then select **Apply** to write the changes.

If both `docker-compose.yml` and `compose.yaml` exist, explicitly select the file you use with Docker Compose. Omitting `-f` or leaving **Write to** blank requires an unambiguous target. RDT keeps the filename and confines Compose edits to the selected file. Applying can also create new preset artifacts.

See the [Python migration rehearsal and flag equivalents](../qa/python-migration.md) and the [cleanup decision](../adrs/0005-keep-cleanup-manual.md).
