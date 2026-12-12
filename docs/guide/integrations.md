---
title: Integrations
---

# Integrations

[Documentation home](../index.md)

## CLI API for scripts

Put the global `--json` flag before the command to receive one JSON document on stdout.

```sh
rdt --json preset list
rdt --json preset show nginx-proxy
rdt --json preset validate postgres --set port=5433
rdt --json add nginx-proxy -f compose.yaml --set config_dir=./proxy --dry-run
rdt --json compose override app --base compose.yaml -f compose.dev.yaml --clear-ports
rdt --json compose diagnose -f compose.yaml -f compose.dev.yaml
rdt --json compose cleanup-preview -f compose.yaml -f compose.dev.yaml
rdt --json compose env -f compose.yaml
rdt --json compose env -f compose.yaml --write-example
```

Supply preset overrides to `add` or `preset validate` through stdin with `--params-stdin`.

```sh
printf '%s\n' '{"port":8187,"config_dir":"./proxy"}' |
  rdt --json add nginx-proxy -f compose.yaml --params-stdin --dry-run
printf '%s\n' '{"port":6380,"publish":true}' |
  rdt --json preset validate redis --params-stdin
```

Stdin accepts one UTF-8 JSON object up to 64 KiB, including whitespace. Use native JSON strings, booleans and signed 64-bit integers written without fractions or exponents. Duplicate keys, trailing JSON and extra fields are errors. Each command accepts one parameter source, selected with `--params-stdin` or `--set`. Both sources use the preset manifest to validate types, defaults and bounds.

Values read from stdin stay out of process arguments. Mark secrets with `secret: true` so previews are redacted. A template can still write a supplied value to project files. Use Compose environment references for service credentials.

Responses have `schema_version: 1` and an `ok` boolean. Successful calls have a `result` object.

| Command | Result fields |
| --- | --- |
| `bundle apply` | `status` is `applied` or `unchanged` on success. `resources` describes the decisions made before writing. |
| `bundle verify` | `resources` compares declared outputs in a [portable project](bundles.md#verify-a-portable-project). A mismatch keeps the report and returns status 1. |
| `bundle plan` | `resources` lists `kind`, `target`, `status` and an optional `reason`. Use [`--check`](bundles.md#plan-a-managed-bundle) to fail CI on drift. |
| `catalog validate` | `valid` is true on success. `presets` lists the local preset IDs in alphabetical order. |
| `catalog add` | `name` and the absolute source directory in `path`. |
| `catalog remove` | `name` identifies the removed registration. |
| `catalog list` | `directory` is the configuration directory for registry entries. `catalogs` is an alphabetical array of objects with `name` and `path`. |
| `preset list` | `presets` is an alphabetical array of IDs. With `--details`, `details` contains one object per preset in the same order, with string fields `id`, `category`, `image`, `ports`, and `healthcheck`. Metadata that cannot be shown is `unavailable`. |
| `preset show` | `preset` and `parameters`. Each parameter has `name`, `type`, `required`, `secret`, and `has_default`. Public declared defaults have a typed `default`. Public integer bounds appear as `min` and `max` when declared. |
| `preset test` | `preset`, `valid` and the number of `scenarios` checked. `profiles` lists the tested profile names in alphabetical order when present. |
| `preset validate` | `preset` and `valid: true`. |
| `compose check` | `valid` is true on success and false on a failed check. Missing-variable errors add a sorted `missing_variables` array. |
| `compose diagnose` | `checks` contain `name`, `status` (`passed`, `failed`, or `skipped`), `message`, and optional `findings`. Check names are `docker_daemon`, `compose_model`, `published_ports`, `host_ports`, and `bind_mounts`. |
| `compose status` | `status` is `available` on success. `services` lists each service's `name`, `state`, and `containers`. Containers have `name`, `state`, `health`, and `ports`. Port entries have `host_ip`, `published`, `target`, and `protocol`. On query failure, `status` is `remote_context`, `context_unavailable`, `daemon_unavailable`, `model_unavailable`, or `query_failed`, and `services` is empty. |
| `compose cleanup-preview` | `files` lists sorted project-relative candidate paths. `environment` lists candidate entries with `file` and `name`, sorted by file then name. Both arrays may be empty. The preview leaves the project unchanged. |
| `compose env` | `required` is a sorted array of required interpolation variable names from the supplied Compose files. With `--write-example` or `--generate`, `file` is `.env.example` or `.env` respectively. Nonempty `added` and `skipped` arrays report variable names without their values. |
| `add`, `compose override` | `status` is `planned` or `applied`. `project_dir` is the cleaned parent of the provided output path. A relative path uses the command's working directory. Each entry in `files` has a project-relative `path` and an `action` of `create` or `update`. A plan also includes the redacted `diff`. |
| `remove` | The usual mutation fields plus `service`, `scope` (`compose` or `override`), `service_present` in the resulting supplied model, and a sorted `dependents` array. |
| `--help` | `usage` contains the CLI help text. |

Failures have `ok: false` and an `error` with a stable `code` and a human-readable `message`. Exit status is 0 for success, 2 for invalid arguments and 1 for other failures in JSON mode. Callers should branch on the code and use the message for display.

| Error code | Meaning |
| --- | --- |
| `invalid_arguments` | The command, flags, or argument combination is invalid. |
| `catalog_error` | Catalog registration or discovery failed. |
| `preset_error` | Preset lookup, inspection, rendering or validation failed. |
| `project_error` | The Compose project could not be read or the requested change could not be planned. This includes conflicts found before writing. |
| `apply_error` | The transaction failed while acquiring the lock, writing, or cleaning up. Inspect the project before retrying. If Compose was committed and lock cleanup failed, the failure also includes `result.status: "applied"`. |
| `compose_unavailable` | The Docker Compose CLI is unavailable. |
| `invalid_compose` | Compose rejected the model or an input file is unavailable. |
| `missing_variables` | Compose reports unresolved interpolation variables. |
| `compose_check_failed` | The check timed out or Compose could not run. |
| `diagnostics_failed` | At least one `compose diagnose` check failed. The response includes all checks under `result.checks`, including skipped checks. |
| `operation_error` | An uncategorized command failure. |

If `compose diagnose` cannot resolve a model, it marks `published_ports`, `host_ports`, and `bind_mounts` as `skipped`. A run with only `passed` and `skipped` checks exits 0. Invalid arguments return `invalid_arguments` without checks.

`compose cleanup-preview` omits `result` on failure. `compose env` omits `result` when input is rejected or the write fails before committing. If the write commits and the project lock cannot be removed, the `apply_error` response includes the environment update under `result`.

Use `--dry-run` to preview a mutation without writing. Its diff redacts existing text on changed lines and hides rendered values for secret-bearing presets. JSON responses use the same redaction rules as text output.

## Use the MCP adapter

Use the `rdt-mcp` executable from the release archive or build it with `make build-mcp`. Configure your MCP client to launch it with an absolute executable path.

```json
{
  "mcpServers": {
    "rdt": {
      "command": "/absolute/path/to/rdt-mcp",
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
| `stack_preview` | `bundle` YAML text, optional `profile`, `compose_file` and `base_file` | Planned file changes and a redacted diff for the ordered bundle |
| `remove_preview` | `service`, optional `compose_file` and `base_file` | Redacted removal diff, direct dependents and service presence after removal |
| `compose_inspect` | Optional `compose_file` and `base_file` | Sorted service names and direct `depends_on` relationships |
| `compose_diagnose` | Optional `compose_file`, `base_file` and `docker_probe` | Dependency declaration check and optional local Docker reachability check |
| `cleanup_preview` | Optional `compose_file` and `base_file` | Unused RDT-generated project file paths and environment variable names |

Pass overrides as a JSON object in `params`, for example `{"preset":"redis","params":{"port":6380,"publish":true}}`. The manifest validates field names, types and bounds. JSON parameter objects are limited to 64 KiB.

Pass Compose file names relative to the configured project directory. Launch the server with the subproject directory to preview a nested Compose project. The default `compose_file` is `compose.yaml`. For an override preview, supply both `base_file` and `compose_file`. All tools are read-only. Preset validation and preview redaction follow the CLI rules. Keep actual credentials in environment variables referenced by Compose. MCP clients can log submitted tool arguments.

### Preview a stack

Create an empty project directory and configure `rdt-mcp` to use it with
`--project-dir`. Call `stack_preview` with these arguments.

```json
{
  "compose_file": "compose.yaml",
  "bundle": "format_version: 1\npresets:\n  - id: redis\n    params: {publish: true, port: 16379}\n  - id: postgres\n    params: {port: 15432}\n"
}
```

The result has `status: planned`. It lists `compose.yaml` as a file to create,
with Redis before Postgres in the diff. The tool leaves the project directory
unchanged and does not start Docker services.

To reproduce the plan from the CLI, save the following as `bundle.yaml` in the
project directory.

```yaml
format_version: 1
presets:
  - id: redis
    params: {publish: true, port: 16379}
  - id: postgres
    params: {port: 15432}
```

```sh
rdt --json add --bundle bundle.yaml -f compose.yaml --dry-run
```

Pass the YAML text itself in `bundle`. The tool accepts up to 64 KiB of YAML,
and uses the same order, validation, and redaction as the CLI.
[Bundle format and customization](bundles.md)

### Inspect and clean up Compose projects

For example, call `remove_preview` with `{"service":"cache","base_file":"compose.yaml","compose_file":"compose.dev.yaml"}`. The diff covers the override entry. Check `service_present` before concluding the service disappears from the supplied model. `dependents` lists services whose direct `depends_on` declarations still reference it.

`compose_inspect` reads the selected Compose files and checks metadata for referenced paths within the configured directory. It projects service declarations and direct dependencies without interpolation. For a base and override, the projection applies `!reset` and `!override` to those declarations. Supply local, static references. Compose includes, extends, traversal, absolute paths and symlink references are rejected.

Calling `compose_inspect` with `{"compose_file":"compose.yaml"}` can produce the following response.

```json
{"services":[{"name":"app","depends_on":["cache"]},{"name":"cache","depends_on":[]}]}
```

`compose_diagnose` uses the same projection to find dependencies absent from the supplied service declarations. It reports checks as `passed`, `failed` or `skipped`. Set `docker_probe` to `true` to let the tool consult Docker's CLI context and check its local daemon. The check has a five-second timeout and is skipped when the CLI or a verified local endpoint is unavailable. The Docker command receives no Compose files and its output is discarded.

Calling `compose_diagnose` with `{}` can produce the following response.

```json
{
  "checks":[
    {"name":"declared_dependencies","status":"passed","message":"All direct dependencies have service declarations."},
    {"name":"docker_daemon","status":"skipped","message":"Docker probe was not requested."}
  ]
}
```

`cleanup_preview` reads the selected Compose files, RDT cleanup records and tracked project files to check for unchanged, unreferenced generated outputs. It reports project-relative paths and variable names. Supply every relevant Compose file in the base and override pair. A project with no verified cleanup candidates returns empty arrays.

Calling `cleanup_preview` with `{}` can produce the following response.

```json
{"files":["config/cache.conf"],"environment":[{"file":".env","name":"CACHE_PASSWORD"}]}
```

## Use the local gRPC API

Use the `rdt-grpc` executable from the release archive or build it with `make build-grpc`. Launch it for one Compose project.

```sh
rdt-grpc --project-dir /absolute/path/to/compose-project --listen 127.0.0.1:8080
```

The server prints its loopback endpoint. Omitting `--listen` selects an available port. Use `--preset-dir` to select a local catalog. The project directory defaults to the process working directory.

Generate client bindings from the [v1 Protobuf contract](https://github.com/Locker-Room-Tools/RDT-GO/blob/main/api/rdt/v1/rdt.proto). It provides `ListPresets`, `DescribePreset`, `ValidatePreset`, `PreviewAdd`, `PreviewRemove`, and `PreviewBundle`. These methods use the same read-only catalog, validation, and Compose preview operations as the CLI. Compose arguments are file names in the configured project directory. Supply both `compose_file` and `base_file` to preview an override.

Parameter keys come from the selected preset manifest. The Protobuf `oneof` carries a string, boolean, or signed 64-bit integer. The manifest checks each value. The [C# example](https://github.com/Locker-Room-Tools/RDT-GO/blob/main/experiments/grpc-dotnet/README.md) runs preset discovery and preview with generated client bindings.

Send up to 64 KiB of inline YAML in the `PreviewBundle` request's `bundle`
field. Omit `compose_file` to preview changes to `compose.yaml`, or supply
`base_file` and `compose_file` to preview an override. The read-only method
returns ordered file actions and the redacted diff. [MCP stack preview example](#preview-a-stack)

For a version 2 bundle, set `profile` to `local` in MCP `stack_preview` or
gRPC `PreviewBundle` to preview the same parameters as
`rdt add --bundle stack.yaml --profile local --dry-run`. Omitting the field keeps the base parameters. Unknown profiles
and profiles on version 1 bundles are invalid. Use a server supporting
profile selection when relying on this field. Older gRPC servers ignore it. [Bundle profiles](bundles.md#select-a-bundle-profile)

## Shared preview contract

`make preview-smoke` exercises the compiled CLI, MCP, and gRPC binaries with the same embedded and custom catalog fixtures. It runs in `make check` and needs no Docker installation.

| Behavior | CLI JSON | MCP | gRPC v1 |
| --- | --- | --- | --- |
| Read-only preview | Pass `--dry-run` to `add`, `add --bundle`, or `remove`. Compose paths use the CLI working directory. | Call `add_preview`, `stack_preview`, or `remove_preview` with file names relative to the configured project directory. | Call `PreviewAdd`, `PreviewBundle`, or `PreviewRemove` with file names in the configured project directory. |
| Success result | The v1 envelope wraps the result. Previews include `status` and `project_dir`. | Structured content contains the result, with a matching text representation. Previews include `status` and `project_dir`. | Typed replies include the preview diff and file actions. Removal also includes scope, service presence, and dependents. |
| Invalid or oversized bundle YAML | `invalid_arguments`, exit status 2 | Tool result with `isError` and diagnostic text | `INVALID_ARGUMENT` |
| Invalid preset parameter | `preset_error`, exit status 1 | Tool result with `isError` and diagnostic text | `INVALID_ARGUMENT` |
| Project conflict, such as a missing removal entry | `project_error`, exit status 1 | Tool result with `isError` and diagnostic text | `FAILED_PRECONDITION` |

The single-preset API uses JSON scalar types in CLI and MCP and Protobuf `oneof` values in gRPC. Bundle previews use YAML scalar types on all three surfaces. All three report whether a secret parameter has a default and omit the secret value.
