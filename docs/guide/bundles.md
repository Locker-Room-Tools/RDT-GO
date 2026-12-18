---
title: Preset bundles
---

# Preset bundles

A bundle is a YAML file containing an ordered list of preset requests. RDT uses
the same batch planner for bundles and multiple preset names. Preview and apply
use the same target Compose files and the same conflict checks.

From a checkout, list the editable examples and inspect their preset parameters.

```sh
ls examples/bundles
rdt preset list
rdt preset show grafana
rdt preset show kafka
```

Copy an example to your project, then preview and apply it.

```sh
cp /path/to/RDT-GO/examples/bundles/prometheus-grafana.yaml bundle.yaml
rdt --json add --bundle bundle.yaml -f compose.yaml --dry-run
rdt add --bundle bundle.yaml -f compose.yaml
```

Bundle options can appear before or after `--bundle`. For example,
`rdt add --no-history --bundle bundle.yaml` and
`rdt add --bundle bundle.yaml --no-history` generate the same files without
a local history entry. When adding presets by ID, put the IDs before the flags.

To add to an existing base using an override, pass
`--base compose.yaml -f compose.override.yaml` on both invocations. Use
`--preset-dir` to select a local catalog.

A format version 1 bundle can combine built-in IDs with [registered team presets](preset-authoring.md#register-a-team-catalog) such as `company/internal-api`. Each machine that uses the bundle must register the referenced catalog names. For a bundle that uses `--preset-dir`, use bare IDs from that directory.

## Verify a portable project

Run `rdt bundle verify` in a fresh checkout with the same preset sources and
profile used to generate the project. This works for files generated with
`rdt add --bundle`, `--no-history` or `rdt bundle apply`. The command runs
offline without opening the project journal or changing files.

```sh
rdt bundle verify stack.yaml -f compose.yaml
rdt --json bundle verify stack.yaml -f compose.yaml --profile local
```

For example, generate the [SQL admin stack](../../examples/bundles/sql-admin.yaml)
once with `rdt add --bundle stack.yaml --profile local --no-history`. Commit
`stack.yaml` and `compose.yaml` after reviewing them. Run the second verification
command above in CI. Use `--preset-dir` to select the same custom catalog on both
machines. Registered catalogs must already be available locally.

Verification compares every declared service, volume, network, config and
secret with its rendered definition. Comments, mapping order and presentation
style may differ. Sequence order, scalar types and literal image pins matter.
Generated companion files must match byte for byte, including line endings.
Keep those files alongside the Compose file at their generated relative paths.

The report lists `unchanged`, `changed`, `missing` or `conflict` for the
declared resources. Unrelated services may coexist. RDT also checks references,
fixed port collisions involving the bundle and named instance isolation.
A resource removed from the bundle is outside the comparison. Review those
removals in version control. The check cannot infer the origin of extra files.

A match exits with status 0. Drift or an operational error exits with status 1.
With `--json`, invalid arguments exit with status 2. A completed comparison
keeps its resource report on drift. Unsafe or unreadable companions fail
verification. File contents and secret-bearing target names stay out of the report.

Use `bundle validate` to check a bundle in isolation. Use `bundle verify` to
compare generated outputs. Use `bundle plan --check` to compare against the
local ownership baseline before managed updates. Successful verification
leaves ownership unchanged.

## Plan a managed bundle

Run a plan against one Compose file before writing anything. A plan reads the selected profile, local preset sources, current project and any existing ownership records. It creates no project files or journal. Registered remote catalogs use their verified offline snapshots.

```sh
rdt bundle plan bundle.yaml -f compose.yaml --diff
rdt --json bundle plan bundle.yaml -f compose.yaml --check
```

The report lists each resource and its status.

| Status | Meaning |
| --- | --- |
| `create` | A new resource can be added. |
| `unchanged` | The current resource matches both the managed baseline and the desired result. |
| `update` | A supported change is available for an unmodified managed resource. |
| `manual_edit` | The current resource differs from the managed baseline. Review local edits. |
| `conflict` | Ownership is ambiguous, a resource is unmanaged or the requested change cannot be applied safely. |
| `removed` | A previously managed definition is absent from the bundle. Review it manually. |

Add `--diff` to see literal image additions and replacements for built-in presets. JSON adds a `diff` string only to affected service rows. RDT hides custom and secret-bearing image values and omits the diff for plans that need manual review. File contents, environment variables and full Compose documents stay out of the report.

A regular plan exits with status 0 for an unchanged project or a plan containing only safe additions and updates. Manual review or an operational error gives status 1. Add `--check` to return 1 for **any** difference, including a new resource. With `--json`, invalid arguments return 2. A completed plan remains available in `result.resources` when a difference causes a nonzero exit.

## Apply and update a managed bundle

Start with a fresh project or a bundle that adds new resources. Use the same bundle path, Compose target and profile for later runs.

```sh
rdt bundle plan bundle.yaml -f compose.yaml
rdt bundle apply bundle.yaml -f compose.yaml
rdt bundle plan bundle.yaml -f compose.yaml --check
```

For example, set the `image` parameter on a Redis preset to a new literal tag in the same file. To pin a digest, use the full reviewed `tag@sha256:…` reference as the parameter. Review the plan before allowing updates.

```sh
rdt bundle plan bundle.yaml -f compose.yaml --diff
rdt bundle apply bundle.yaml -f compose.yaml --update
```

The first apply records the resources it creates. An identical replay leaves project files and history untouched. The default allows new resources. Changing a managed service image requires `--update`. RDT rechecks the plan under the project lock. It preserves comments and unrelated services. An edited resource, an unsupported change or a removed definition blocks the entire write. RDT never deletes a service, volume or generated file to reconcile a bundle.

A managed selection belongs to one project directory, Compose filename, resolved bundle path and profile. Version 1 uses the preset ID for each instance. Version 2 uses the name and preset ID. Moving the bundle, copying the project or changing profiles does not transfer ownership. Use separate project directories for profiles that generate the same files. Changing the preset directory or replacing a registered catalog with a different source can also cause an ownership conflict. Rotating a verified pin at the same remote source preserves its identity. A pre-existing service remains unmanaged even if its contents match. This includes services created by `rdt add --bundle`, which retains its additive behavior.

The project lock coordinates RDT commands. Wait for the command to finish before editing project files with another program. If a process is killed, first confirm the writer has stopped, inspect the project and follow the [stale lock guidance](compose.md#file-writes-and-recovery). Run `rdt history -f compose.yaml` to check the interrupted write, then plan again. RDT can recover a completed publication only when the file identities and contents match the journal. Review any partial files manually.

Keep the previous bundle and project files in version control. To revert an image change, restore the previous parameter and review another plan before applying with `--update`. Managed writes have their own [history entries](history.md#storage-and-removal) and are ineligible for `rdt undo`.

## Export a supported Compose file

Run `rdt bundle export -f compose.yaml` to print editable YAML. Use a new
destination when redirecting stdout. A shell opens the destination before RDT
reads the source, so redirecting to the input file would truncate it.

```sh
rdt bundle export -f compose.yaml > recovered.yaml
rdt bundle validate recovered.yaml
rdt add --bundle recovered.yaml -f fresh-compose.yaml --dry-run
```

With `--json`, read the YAML string from `result.bundle`. The command reads one
regular Compose file. It leaves the source untouched and does not consult the
Docker daemon, environment files, mounted files or generated companions.

Export supports the built-in PostgreSQL, pgAdmin, Redis, Valkey, MySQL,
MariaDB, phpMyAdmin, MongoDB, mongo-express, Kafka, Kafka UI, Seq, ZooKeeper,
Elasticsearch and Kibana templates with default images and optional loopback
ports. Named instances use format version 2. Supported database references,
Kafka bootstrap references and Kafka internal listener ports survive export.
For a version 1 stack like [Kafka with Kafka UI](https://github.com/Locker-Room-Tools/RDT-GO/blob/main/examples/bundles/kafka-ui.yaml),
export can reconstruct `kafka:19092` from the local broker's internal listener.
The generated client endpoint must match the Compose file. External broker
addresses and credentials cannot be recovered this way.

Templates with generated companion files, including RabbitMQ, require a
manually maintained bundle. The exported bundle captures the effective
configuration of the selected profile. Export preserves the order of services, instance names,
published ports and supported references. It omits comments and formatting.

RDT checks whether rendering the candidate bundle reproduces the complete
Compose mapping. A service name or image alone cannot establish identity.
Custom image tags, literal credentials, extra services or resources, unsupported
edits, aliases and ambiguous matches cause an error with no partial output.
Keep a manually maintained bundle for these projects.

## Customize a bundle

Keep `format_version: 1` and list the preset IDs under `presets` in the
order you want them added. Each ID can appear once. Set overrides in the
optional `params` mapping for each item. Use YAML strings, integers, and
booleans that match the parameter types shown by `rdt preset show`. Quote a
numeric-looking value when the parameter expects a string. Omitted
parameters use the preset's defaults. A bundle contains one YAML document
and can be up to 64 KiB.

- Grafana uses a Prometheus datasource at `http://prometheus:9090` on the
  Compose network. Grafana is published at `http://127.0.0.1:3000`.
  [Prometheus and Grafana bundle](https://github.com/Locker-Room-Tools/RDT-GO/blob/main/examples/bundles/prometheus-grafana.yaml)
- Kafka UI uses the broker's internal listener. If you change Kafka's
  `internal_port`, update the port in `bootstrap_servers` to match.
  Kafka UI is published at `http://127.0.0.1:8090`.
  [Kafka and Kafka UI bundle](https://github.com/Locker-Room-Tools/RDT-GO/blob/main/examples/bundles/kafka-ui.yaml)

Published port overrides change the port on your host. Services on the
Compose network continue to use their internal port and service name.
Use `rdt add --bundle bundle.yaml --auto-port --dry-run` to preview replacements
for conflicting default ports on supported presets. An explicit `params.port`
is preserved, and a known conflict for it fails the plan.

## Use named instances

Use `format_version: 2` to run multiple instances of a supported
preset. Every entry needs a unique `name`, which becomes its Compose service
name and network hostname. Use a lowercase ASCII letter first, followed by
lowercase ASCII letters, digits or hyphens, with a letter or digit last and a
maximum of 63 characters. The supported built-ins are `postgres`, `pgadmin`,
`mysql`, `mariadb`, `phpmyadmin`, `prometheus`, `grafana`, `redis`, `valkey`,
`mongodb`, `mongo-express`, `rabbitmq`, `kafka` and `kafka-ui`.

A [local catalog](preset-authoring.md#named-instances-in-a-local-catalog) can
also declare named presets. Use the same `--preset-dir` for validation,
generation, plan, apply and verify. All IDs, provider links and profile keys
resolve inside that directory, including profiles you have not selected.
Keep using version 1 for presets without an `instance` declaration and for
qualified IDs such as `team/web`.

Run `rdt preset show pgadmin` to see which instance to reference. The
**Named instances (bundle v2)** section below the standalone defaults lists
the reference key, whether it is required, the accepted presets and the
internal address each produces. In the example below, `postgres` is the
accepted preset ID and `reports-db` is the instance name to put in the bundle.
If the target is missing or incompatible, `rdt bundle validate` lists matching
instances in the bundle. You choose the target even when only one matches.

```yaml
format_version: 2
presets:
  - id: postgres
    name: orders-db
    params: {port: 15432}
  - id: postgres
    name: reports-db
    params: {port: 15433}
  - id: pgadmin
    name: reports-admin
    references: {db_host: reports-db}
```

Use `references.db_host` to connect a named pgAdmin instance to a PostgreSQL
instance in the same bundle. Omit the reference to start pgAdmin without a
preconfigured server. Set pgAdmin's `params.db_user` if the PostgreSQL instance
uses a username other than `postgres`. `references.prometheus_url` is required for named
Grafana and selects a named Prometheus instance. References use the exact
instance name. They configure the internal address and wait for the provider's
healthcheck. Set host publications separately with `params.port`, `params.publish`,
or `--auto-port`. Database clients use the preset's internal port.

A named phpMyAdmin instance requires `references.db_host` pointing to one
MySQL or MariaDB instance. It uses port 3306 on the Compose network even
when you publish a different host port. Use the database account at login.
The generated admin service receives no database credentials.

Try the [SQL admin bundle](../../examples/bundles/sql-admin.yaml) with
`rdt add --bundle sql-admin.yaml --profile local --dry-run`. The two
databases have separate volumes and credentials. Only the reports database
is linked to phpMyAdmin.

Named mongo-express requires `references.db_host` pointing to MongoDB.
The [documents example](https://github.com/Locker-Room-Tools/RDT-GO/blob/main/examples/bundles/documents.yaml)
uses `documents` for the database and `viewer` for its client. Supply
`RDT_VIEWER_MONGO_USER` and `RDT_VIEWER_MONGO_PASSWORD` for an account on
that database with the admin authentication database. Encode special characters
in these two URI components. The client also requires its own HTTP basic
authentication credentials. RDT never copies the database credentials.

Named Kafka UI requires `references.bootstrap_servers` pointing to a Kafka
instance. In the [events example](https://github.com/Locker-Room-Tools/RDT-GO/blob/main/examples/bundles/events.yaml),
the `local` profile connects the UI to `events:19092` inside Compose and
publishes the broker at `localhost:29092` for host applications. Each Kafka
instance is a separate single-node broker. Both named clients wait for their
provider to become healthy.

Each stateful instance gets a project-scoped `<name>-data` volume.
phpMyAdmin, mongo-express and Kafka UI declare no storage. The
[queues example](https://github.com/Locker-Room-Tools/RDT-GO/blob/main/examples/bundles/queues.yaml)
shows two RabbitMQ instances with separate configuration files. Generated files live
under `<config_dir>/<name>/`. Host environment variable names start with `RDT_`
and the uppercased instance name with underscores in place of hyphens. For
example, `reports-db` reads `RDT_REPORTS_DB_POSTGRES_USER`,
`RDT_REPORTS_DB_POSTGRES_PASSWORD`, and `RDT_REPORTS_DB_POSTGRES_DB`. The
environment variables inside the container retain the names expected by the
image.

Validate the file with `rdt bundle validate bundle.yaml`, and preview it with
`rdt add --bundle bundle.yaml -f compose.yaml --dry-run`. After applying, use
`rdt compose env -f compose.yaml` to list the required variables, then supply
their values in your environment or a local, untracked `.env` file. Named
instances check the selected Compose files for existing environment references,
aliases on the default network, and volume names that could refer to the same
storage. These checks use the Compose files as written, so existing aliases
and explicit volume names must be literal values.

## Select a bundle profile

A version 2 bundle can define a top-level `profiles` mapping. Each profile
maps instance names to parameter overrides. Profile names use the same
lowercase format as instance names.

```yaml
profiles:
  development:
    inventory-db:
      image: 'postgres:${PROFILE_POSTGRES_TAG:-16-alpine}'
      port: 25432
    inventory-admin:
      publish: false
  demo:
    inventory-db:
      port: 35432
    inventory-admin:
      port: 15050
```

With a copy of the example saved as `bundle.yaml`, select the same profile
for validation, preview, and apply. [Inventory profiles example](../../examples/bundles/inventory-profiles.yaml)

```sh
rdt bundle validate bundle.yaml --profile development
rdt add --bundle bundle.yaml --profile development -f compose.yaml --dry-run
rdt add --bundle bundle.yaml --profile development -f compose.yaml
```

The selected profile's values take precedence over each instance's `params`.
The preset fills remaining parameters with its defaults. Omitting `--profile`
uses the base parameters. The instance order, names, and references are fixed
for every profile. All profiles must use declared instance names and preset
parameter keys. Validation checks the selected values against preset types and
bounds. Compose expressions remain in rendered values for Docker Compose to
resolve at runtime.

Compose profiles control service activation independently. Select the same
bundle profile with `--profile` in the CLI or the optional `profile` field in
MCP `stack_preview` and gRPC `PreviewBundle`. Omit it to preview the base parameters.

## Validate a bundle in CI

```sh
rdt bundle validate bundle.yaml
rdt --json bundle validate bundle.yaml --preset-dir ./presets
```

Validation parses the bundle and renders every preset in memory. It checks
parameter types, duplicate definitions, fixed published port conflicts,
generated file clashes, and Compose references within the bundle. It reads
the bundle and preset catalog without opening a Compose project, invoking
Docker, or writing Compose files, generated files, or state.

Use `rdt add --bundle bundle.yaml --dry-run` with your target Compose paths
for a bundle that depends on services or resources defined in an existing
project. That preview also checks for conflicts with the target files and
can preview port allocation with `--auto-port`. Standalone validation
checks the configured ports and leaves Compose variable expressions unresolved.

## Build a stack in the terminal

Run `rdt` and press `s` in the preset catalog to open the stack builder for
the selected catalog. Use the arrow keys to select a row and Enter to open it.
Choose **Change bundle format** or press `n` before adding items to build a
version 2 stack. To use local presets, open their catalog with Ctrl+O before
opening the builder. Enter an instance name and any
reference to another instance when editing a named preset.

- `o` opens a regular YAML file using the selected catalog. Enter defaults to
  `bundle.yaml`. The builder checks the base stack before replacing a draft.
  If a draft already contains entries, choose whether to discard them.
- Uppercase `P` selects base settings or a profile for preview and apply.
  The editor always changes the base. Profile values take precedence during
  preview. Renaming or deleting an instance also updates its profile entries.
- `a` opens the preset picker. Press `/` to search there.
- `r` lists compatible companions for named presets in the selected catalog
  and for built-in presets in version 1. For example, choose
  Kafka UI after adding Kafka or pgAdmin after adding PostgreSQL. Review the
  connection and save the proposed settings to add the companion. Cancel
  with Esc. The builder skips companion types already in the stack.
- Enter on a preset opens its parameters. Use Tab and Shift+Tab to move between
  fields and buttons, and Space to toggle a checkbox. **Save** or F4 updates the
  item. Esc returns to the stack with its previous saved settings.
- In a version 2 preset with a reference, press F3 to cycle through compatible
  instances in stack order. New entries start with the only compatible target
  when there is exactly one. Change or clear the field before saving as needed.
  You can also type a name, including the name of
  an instance you plan to add later. F4 saves your selection to the draft.
- `u` and `d` move the selected preset up or down. Delete removes it.
- `g` shows the named references in a version 2 draft. Each arrow points
  from a consumer's parameter to its provider. A `!` marks a missing required
  reference, a missing target or an incompatible preset. Press Enter to edit
  the selected instance. This view only covers explicit bundle references.
  Use the full preview to validate the stack against the Compose project.
- `p` previews the full stack against the selected Compose files. Press `f`
  to list the planned files and Enter to inspect a single redacted diff.
  Esc returns to the list, then to the full preview. The same file browser
  is available when previewing a single preset.
- From the full preview, press Tab to focus **Apply** and Enter to apply the
  entire stack as one change. Esc cancels the preview and retains the draft.
- `w` validates the standalone bundle and saves editable YAML. The path must
  be unused. A saved copy retains all profile overrides, including inactive
  profiles. RDT regenerates the YAML and omits comments and formatting.
  The original file stays untouched. Secret inputs stay in the draft and can be used when applying from
  the TUI. Clear them before saving a bundle. Set the Compose paths and any
  runtime flags separately when applying the saved file.

Use **Compose files** to change the preview and apply target. Esc returns to
the catalog. Press `s` again to continue editing the draft for that catalog.

## Environment variables and project validation

Use Compose variable expressions in string overrides that render into Compose
values. For example, set the Prometheus `image` parameter to
`'prom/prometheus:${PROMETHEUS_TAG:?set PROMETHEUS_TAG}'`. Docker Compose resolves these expressions when loading the project.
The Grafana preset already uses Compose references for `GRAFANA_USER` and
`GRAFANA_PASSWORD`. Supply them through your environment or a local, untracked
`.env` file before starting the services. Run
`rdt compose env -f compose.yaml` to see which variables the generated Compose
file requires.

RDT checks every item and validates Compose references and startup dependencies
against the merged files before writing. Select self-contained Compose files
because bundle reference validation requires Compose files without `include` or `extends`.
Run `rdt compose check -f compose.yaml` with the environment set to validate the
resolved project before launch.
