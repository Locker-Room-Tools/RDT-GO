---
title: Custom presets
---

# Custom presets

[Documentation home](../index.md)

## Start a preset

Create a local catalog directory and initialize a preset with a manifest and a Compose template.

```sh
mkdir -p ./presets
rdt preset init my-web --preset-dir ./presets
rdt preset validate my-web --preset-dir ./presets
rdt add my-web --preset-dir ./presets -f my-web.compose.yaml --dry-run
```

Use a lowercase ASCII letter at the start of the ID, followed by lowercase ASCII letters, digits, or hyphens. `init` refuses a symbolic link as the catalog directory and requires the preset location to be unused. The catalog filesystem must support publishing the complete preset directory without replacing an existing entry.

Edit `./presets/my-web/preset.yaml` to change the default image or add parameters. Edit `compose.yaml.tmpl` in the same directory to change the service. With `rdt --json preset init`, `result.preset` holds the ID, `result.directory` holds the preset directory, and `result.files` lists the file names relative to it.

## Build and test a linked pair

Start in a fresh Git checkout with `rdt` on your PATH. Create the provider first so the consumer can read its internal port.

```sh
mkdir -p presets
rdt preset init site --type provider --preset-dir ./presets
rdt preset init probe --type consumer --provider site --preset-dir ./presets
rdt catalog validate ./presets
rdt preset test site --preset-dir ./presets
```

The provider serves HTTP on port 80. The consumer opens a TCP connection when you start the service with Compose. You can omit `--provider` when exactly one preset in the directory declares an endpoint. Without `--type`, `init` creates a standalone preset.

Save this as `stack.yaml`. The reference selects the instance named `web`. The `quick` profile shortens the connection timeout from five seconds to two.

```yaml
format_version: 2
presets:
  - {id: site, name: web}
  - id: probe
    name: check
    references: {host: web}
profiles:
  quick:
    check: {timeout: 2}
```

```sh
rdt preset test probe --preset-dir ./presets --bundle stack.yaml
rdt add --no-history --bundle stack.yaml --profile quick --preset-dir ./presets --dry-run
git add presets stack.yaml
git commit -m "Add web service and connection probe"
```

Share the commit with your team. Anyone with the same checkout can run the following checks from the repository root, including in CI. Neither check registers a catalog, writes generated files or requires Docker.

```sh
rdt --json catalog validate ./presets
rdt --json preset test probe --preset-dir ./presets --bundle stack.yaml
```

- `catalog validate` checks manifests, provider declarations, template files and template syntax. The directory must contain at least one preset.
- `preset test` renders a preset with its defaults. With `--bundle`, the stack must include the requested preset. RDT renders the entire base stack and each profile in alphabetical order. This example checks two scenarios. A failed check exits with a nonzero status.

### Editor support

Copy the [preset schema](../schemas/preset.schema.json) and [stack schema](../schemas/stack.schema.json) into `docs/schemas/` in your checkout. With the YAML extension for VS Code, add these associations to `.vscode/settings.json`.

```json
{
  "yaml.schemas": {
    "./docs/schemas/preset.schema.json": ["**/preset.yaml"],
    "./docs/schemas/stack.schema.json": ["**/stack.yaml"]
  }
}
```

The schemas describe the manifest and both stack formats. Keep the CLI checks in CI to catch missing templates, duplicate instance names, invalid references and parameter values that depend on the catalog.

## Use a local preset

The examples below use the [example-web preset](https://github.com/Locker-Room-Tools/RDT-GO/tree/main/examples/presets/example-web).
Run them from the RDT Go repository root with `rdt` on your PATH.

```sh
rdt preset list --details --preset-dir ./examples/presets
rdt preset show example-web --preset-dir ./examples/presets
```

```sh
rdt add example-web --preset-dir ./examples/presets -f example.yaml \
  --set image=nginx:stable-alpine --set port=8181 --set config_dir=./example-config
```

Use `rdt preset list --details` to see the category, default image, default published ports, and whether the preset configures a healthcheck. Compose metadata is unavailable when the preset cannot render safely with defaults.

`--preset-dir` selects a catalog. The requested ID resolves to a subdirectory within that catalog. To add a preset, create a directory containing `preset.yaml` and the referenced templates. Use the same structure under [`internal/preset/builtin/`](https://github.com/Locker-Room-Tools/RDT-GO/tree/main/internal/preset/builtin) to embed it on the next build. The local example shows the complete layout.

Check a preset in memory before adding it. The command accepts the same catalog and parameter overrides as `rdt add`.

```sh
rdt preset validate example-web --preset-dir ./examples/presets --set port=8181
```

Validation checks the manifest, parameter values, artifact paths, rendering and Compose fragment structure. For the full Docker Compose check, generate the project in a temporary directory and run `docker compose -f <compose-file> config --quiet` on it. Use `rdt add --dry-run` with the target project to check conflicts.

## Named instances in a local catalog

Try the [local stack example](https://github.com/Locker-Room-Tools/RDT-GO/tree/main/examples/local-stack) from the repository root.

```sh
cd examples/local-stack
rdt preset show cache-check --preset-dir ./presets
rdt bundle validate stack.yaml --profile local --preset-dir ./presets
rdt add --bundle stack.yaml --profile local --preset-dir ./presets --dry-run
```

The example defines its own `redis` preset. The `probe` client references
`orders`, even though the provider appears later in the file. The local
profile changes its listener to 6380 while `sessions` keeps 6379. The preview
shows the client command and the health dependency. RDT starts no containers.

Keep `format_version: 1` in each preset manifest. Add an `instance` mapping
to opt into v2 bundles. For example, the provider declares its internal
listener as an integer parameter with a default and bounds from 1 to 65535.

```yaml
instance:
  storage: data
  service_port_parameter: listener
```

For a fixed listener, use `service_port: 6379` instead. A provider needs an
enabled healthcheck with a test. Declare the consumer's reference in its
own manifest.

```yaml
instance:
  storage: none
  reference:
    parameter: host
    providers: [redis]
    required: true
    value: host
    port_parameter: server_port
```

Use a non-secret string destination. With `host`, the provider name goes
into that string and its internal port goes into a separate non-secret
integer parameter with port bounds and a default. For `host_port` or
`http_url`, omit `port_parameter` and use the combined address. In the
bundle, write `references: {host: orders}`. RDT fills the destination
parameters after selecting the profile. A consumer has one outgoing link
and cannot itself provide a listener.

- Render exactly one service. Use `{{ instanceService "redis" }}` for its
  key and `{{ .Instance }}` to scope generated files under `<name>/`.
- With `storage: data`, define one empty top-level volume `<name>-data`
  and mount it once. With `storage: none`, omit volumes and mounts.
- Leave dependencies and networking to RDT. Use the default Compose network
  without service aliases, fixed container names or extra resources.
- Set explicit environment values. Use `requiredEnv` or `defaultEnv` so host
  variables have the instance prefix. Avoid inherited keys and `env_file`.
- Select one local directory for the whole stack. Catalog-qualified IDs,
  remote catalogs and mixed sources are outside this mode. Save the original
  stack alongside the catalog. Compose export only recognizes supported
  built-in models.

The same files work with the terminal builder. Use Ctrl+O to open the
`presets` directory, then press `s` and `o` to open `stack.yaml`.
MCP and gRPC previews use the server's startup `--preset-dir`. A bundle
cannot change the server's catalog.

## Register a team catalog

Register a local checkout or directory once to use its presets from any project.

```sh
rdt catalog add company ./examples/presets
rdt catalog list
rdt preset show company/example-web
rdt preset validate company/example-web
rdt add company/example-web -f example.yaml --dry-run
```

The catalog name must start with a lowercase ASCII letter and contain up to 63 lowercase letters, digits, or hyphens. It must end with a letter or digit. The name `builtin` is reserved and each registered name is unique. The preset's directory and manifest still use the bare ID, such as `example-web`.

The CLI stores an absolute path in your user configuration and reads templates directly from that directory. You can list, complete, validate, and use the registered presets offline. The default catalog view combines built-in IDs with qualified registered IDs. Unqualified IDs select built-ins. An explicit `--preset-dir` selects that directory exclusively and takes bare IDs. MCP and gRPC use their own configured catalog directories.

Registration checks the manifests, declared template files, and template syntax. Runtime validation checks rendered templates and output paths with the actual parameter values. RDT treats templates as data and never runs catalog scripts. Review a generated Compose plan before you start its services.

Run `rdt catalog remove <name>` to unregister a catalog. The command removes the registration and keeps the source directory, any cached snapshots, and any generated project files. If you move a catalog, unregister it and register its new location.

## Pin a remote catalog

Obtain the exact Git commit ID and SHA-256 of the corresponding ZIP from a trusted publisher. Supply the digest as 64 lowercase hexadecimal digits and verify it through a trusted channel before registering it. Catalog verification compares the archive to the supplied digest, checks its revision marker, and validates the preset definitions. The publisher is responsible for making the ZIP from the advertised commit and for the content it publishes. Review Compose templates and their effects before starting the generated services.

```bash
rdt catalog add-remote company --url https://catalogs.example.org/company \
  --revision "$CATALOG_REVISION" --sha256 "$CATALOG_SHA256"
rdt preset validate company/team-db
rdt add company/team-db --dry-run
```

The source URL is a credential-free HTTPS base path. RDT requests `<base>/<revision>.zip` directly using system TLS verification. The base URL must omit user information, query strings, and fragments. Use a URL with no secrets in its path. Redirects require configuring the final host as the source.

Publish a ZIP with `catalog.revision` at its root. This text file contains only the full lowercase Git commit ID followed by a single newline. Place the same catalog layout used by local registrations under `presets/`. Use portable paths with ASCII letters, digits, periods, underscores and hyphens. The ZIP can contain directories and non-executable regular files. RDT treats templates as data and has no catalog script hooks. Limits are 16 MiB for the ZIP, 64 MiB after extraction, and 1,024 entries.

To rotate a pin, obtain the next trusted revision and digest and set both together. The active pin changes only after the new snapshot passes verification. `rdt catalog list` shows the active revision. Preview and add verify and read the private local snapshot, including when the source is offline.

```bash
rdt catalog update company --revision "$NEXT_REVISION" --sha256 "$NEXT_SHA256"
rdt catalog update company --revision "$CATALOG_REVISION" --sha256 "$CATALOG_SHA256"
```

Previously verified snapshots are kept by digest, so the second command can roll back offline. Running `rdt catalog update company` verifies the active cache and fetches its pinned ZIP if that snapshot is missing. To change the source URL, run `rdt catalog remove company` and register the replacement source with a trusted pin. Removal waits for an in-progress update of the same catalog.

The ZIP and extracted presets live in `catalog-cache/<sha256>/` beside the registry directory. RDT rechecks both against the pin and rejects missing, additional, or altered snapshot entries. Keep the local registry under your control because it defines which pin is trusted. If a snapshot is damaged, find its directory using the path shown by `rdt catalog list`, move the whole digest directory out of the cache, and run `rdt catalog update <name>` to restore the same pin. Keep old snapshots you want available for offline rollback.

## Manifest and templates

A v1 manifest declares `format_version: 1`, a matching `id`, a `compose` template, an optional `category`, optional `parameters`, and optional `files`. Parameters declare `type: string|integer|boolean` and may have a typed YAML `default`, `required: true`, or `secret: true`. Required parameters need a value when no default is declared. Optional parameters without a default use the zero value of their type. Overrides use repeated `--set key=value` flags, with the last value winning for a key. Boolean overrides are `true` or `false`. Integers are base 10.

Integer declarations can set inclusive `min` and `max` limits, for example `port: {type: integer, default: 8080, min: 1, max: 65535}`. Specify either limit on its own or both together. The default and the resolved value must fall within the limits.

Templates use Go `text/template` with `.Params.<key>` and the `quote` helper for string values in YAML. A template can use `rejectParam "parameter_name"` to reject a combination of settings and report the declared parameter name. The rendered Compose fragment defines exactly one service and can also declare volumes, networks, configs, and secrets. Each item in `files` has a template `source` and a project-relative `path`. Use `.Files.<key>` for the path in Compose, including the `./` prefix needed for bind mounts. Apply `dir` to a file path to mount its parent directory. Output path templates receive only non-secret parameters. Preset templates receive no environment variables.

A file can declare a `when` template that renders `true` or `false` using non-secret parameters. Use `index .Files "key"` to check for a conditional file in the Compose template. The `hostname "parameter_name"` helper validates a string parameter as a single ASCII hostname and returns it for use in server configuration.

Dry-run shows the file changes and redacts existing text on changed lines. When a preset uses a secret parameter, dry-run redacts its generated content too. Use Compose environment references for credentials when possible. A literal secret supplied with `--set` is part of the command invocation and can be visible in shell history or the process list.

Rendering errors identify the source file or the `files.<key>.path` field in the manifest. When available, the line number is relative to that template. Diagnostics omit template expressions and parameter values.
