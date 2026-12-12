## Context

**Proposal for 2.11.0.** The supported inputs and outputs below use 2.10.1 as the baseline. The manifest excerpts and CLI display are proposed changes.

In the shipped [events example](../../../examples/bundles/events.yaml), the only connection the author needs to choose is the broker instance.

```yaml
format_version: 2
presets:
  - id: kafka
    name: events
  - id: kafka-ui
    name: events-ui
    references: {bootstrap_servers: events}
profiles:
  local:
    events: {internal_port: 19092, publish: true, port: 29092}
```

The example above omits unrelated services and overrides. The generated UI connects to `events:9092` by default and `events:19092` with `--profile local`. The published port `29092` is for the host. A saved stack keeps `events` as the target so switching profiles can recompute the address.

The proposed `rdt preset show kafka-ui` output adds a section below the existing parameter table.

```text
Named instances (bundle v2)
  Required reference   references.bootstrap_servers
  Accepts              kafka
  Address              <instance>:<internal_port>
```

With two brokers, an omitted reference should produce an actionable error such as `bundle instance "ui" — references.bootstrap_servers must select a named kafka instance. Choose "east" or "west".` If no broker exists, name the accepted preset ID. Never add a service or choose a target during generation.

## Decisions

### Put the rule next to the template

Extend the existing strict manifest reader with one optional `instance` mapping for embedded presets. Keep preset `format_version: 1` and bundle `format_version: 2` independent. No block means no named instance support. Older binaries ship their own manifests. External manifests using this reserved block receive an unsupported-source error in 2.11.0. All other unknown keys remain errors.

The YAML stream below groups excerpts for review. Each built-in `preset.yaml` remains a single document.

```yaml
# kafka/preset.yaml
instance:
  storage: data
  service_port_parameter: internal_port
---
# kafka-ui/preset.yaml
instance:
  storage: none
  reference:
    parameter: bootstrap_servers
    providers: [kafka]
    required: true
    value: host_port
---
# mysql/preset.yaml and mariadb/preset.yaml each use this block
instance:
  storage: data
  service_port: 3306
---
# phpmyadmin/preset.yaml
instance:
  storage: none
  reference:
    parameter: db_host
    providers: [mysql, mariadb]
    required: true
    value: host
    port_parameter: db_port
```

Use a closed set of address formats. A provider exposes one internal port to the resolver. A consumer describes how to place the provider name and port in its own existing parameters. The consumer template retains its own credential variables. The editor can list valid targets without rendering a stack. Arbitrary expressions, cross-preset parameter reads and an additional registry would each introduce a second language or lookup step for these five rules.

| Consumer | Storage | Reference | Required | Provider | Internal port | Derived inputs |
| --- | --- | --- | --- | --- | --- | --- |
| pgadmin | data | db_host | no | postgres | 5432 | host + db_port |
| phpmyadmin | none | db_host | yes | mysql, mariadb | 3306 | host + db_port |
| mongo-express | none | db_host | yes | mongodb | 27017 | host + db_port |
| grafana | data | prometheus_url | yes | prometheus | 9090 | http_url |
| kafka-ui | none | bootstrap_servers | yes | kafka | internal_port (default 9092) | host_port |

All six provider presets use `storage: data`. Redis, Valkey and RabbitMQ declare only `storage: data`. The table is a migration checklist. Production code will read the manifests.

### Check the catalog before resolving a stack

- Require `storage` to be `data` or `none`. For `data`, keep the single empty top-level volume definition `<instance>-data` and existing mount and companion file checks. For `none`, reject both volume definitions and service mounts.
- A provider declares exactly one of `service_port` (integer from 1 to 65535) and `service_port_parameter` (an existing non-secret integer with a valid default and port bounds). Keep published host ports out of the declaration. Presets that supply no endpoint omit both fields.
- Allow at most one `reference`. Require an explicit boolean `required`, a nonempty list of distinct provider IDs, a non-secret string destination and a known `value`. Each provider must resolve to a named built-in with an endpoint. Reject self-links. Limit this release to direct links by disallowing providers that also declare a reference.
- `host` sets the instance name and requires `port_parameter`, a distinct non-secret integer destination with valid port bounds. `host_port` sets `<name>:<port>` and `http_url` sets `http://<name>:<port>`. Both forbid `port_parameter`.
- Check schema and parameter types while reading each manifest. Check cross-preset rules against the complete embedded catalog, independently of file order. Verify each supported provider renders an enabled healthcheck in the compatibility tests. Keep Kafka listener conflicts in the Kafka template.

### Resolve once per operation

1. In `internal/preset`, expose validated instance metadata from the loaded catalog. Replace the ID switch in `SupportsInstances`. Return read-only views or copies. Keep catalog lookup independent of `internal/add`.
2. Preserve bundle parsing and existing profile checks, including validation of unknown keys and explicit reference overrides in inactive profiles. Select the profile on a copy. Index all named requests before resolving links so forward references work.
3. In `internal/add`, replace the provider switch in `bindInstance` with metadata lookup. Check the base and effective requests for reserved destination parameters, including `db_port` on unlinked pgAdmin. Resolve only explicit targets in the same bundle. For optional absence, retain consumer defaults and add no dependency.
4. Read a parameterized port through the same typed conversion and default path used by rendering, including editor text values. Copy effective consumer overrides before inserting derived values. Add `depends_on.<target>.condition: service_healthy` through the existing resource pass. Keep alias, environment, file, project ownership and volume checks intact.
5. Share this path between batch generation and managed planning, including verify and read-only previews. A validation failure must precede project writes. For reference errors, keep the current error category and append compatible instance names in lexical order without echoing parameter values.
6. In the named stack editor, derive eligible consumers by looking up which declarations accept the selected provider. Preserve duplicate suppression, explicit confirmation, optional unlinking and profile-preserving saves. Leave v1 suggestions and existing Compose discovery alone.
7. For export, use the declaration to recover the reference key from a candidate dependency. Keep the existing supported-template checks and full regeneration comparison. A declared link alone cannot prove the original inputs or make companion files exportable.

### Bound the release

The first release gives users discoverable links and consistent errors while preserving generated projects. It exercises every rule on a fixed catalog. Standalone presets and v1 stacks retain their manual connection parameters. Consumers may share a provider. The one-link limit applies to each consumer, so a valid graph has depth one and needs no general graph traversal. No new stack keys, implicit wiring, multiple outgoing links, runtime inspection, state store or catalog download is involved.

A follow-up can enable a single explicitly selected `--preset-dir` for named bundles. The current profile reader calls `preset.Describe(request.ID, "")` before local source selection. A local preset called `kafka` could otherwise be validated against the embedded schema. The follow-up needs three checks before lifting the restriction.

- Select one source before checking any profile, including inactive ones. Resolve providers only there. Reuse the same loaded definitions for validation and rendering. Test a local ID that shadows a built-in and a missing provider.
- Require exactly one service with the requested name, an enabled provider healthcheck, no template-supplied dependencies and isolated resources. Start with a fixture containing a local provider and consumer and reject extra services, shared volumes and environment collisions before writes.
- Preserve canonical source identity for managed projects and server-configured roots for previews. Keep qualified and remote IDs separate until their pinning and mixed-source behavior are specified.

## Verification and rollback

Use the [implementation checklist](tasks.md) to compare 2.10.1 and the candidate in separate temporary directories. Compare Compose, companion files and managed no-op plans with the same inputs. A moved default, leaked host port or new export acceptance blocks the migration. Since stacks and persistent formats stay unchanged, reverting the manifest and reader changes together restores the previous behavior without rewriting user files.
