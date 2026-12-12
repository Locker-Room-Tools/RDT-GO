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

To unregister a catalog, delete its `<name>.json` entry from the configuration directory printed by `rdt catalog list`. This leaves the source directory and any generated project files in place. If you move a catalog, unregister it and register its new location.

## Manifest and templates

A v1 manifest declares `format_version: 1`, a matching `id`, a `compose` template, an optional `category`, optional `parameters`, and optional `files`. Parameters declare `type: string|integer|boolean` and may have a typed YAML `default`, `required: true`, or `secret: true`. Required parameters need a value when no default is declared. Optional parameters without a default use the zero value of their type. Overrides use repeated `--set key=value` flags, with the last value winning for a key. Boolean overrides are `true` or `false`. Integers are base 10.

Integer declarations can set inclusive `min` and `max` limits, for example `port: {type: integer, default: 8080, min: 1, max: 65535}`. Specify either limit on its own or both together. The default and the resolved value must fall within the limits.

Templates use Go `text/template` with `.Params.<key>` and the `quote` helper for string values in YAML. A template can use `rejectParam "parameter_name"` to reject a combination of settings and report the declared parameter name. The rendered Compose fragment defines exactly one service and can also declare volumes, networks, configs, and secrets. Each item in `files` has a template `source` and a project-relative `path`. Use `.Files.<key>` for the path in Compose, including the `./` prefix needed for bind mounts. Apply `dir` to a file path to mount its parent directory. Output path templates receive only non-secret parameters. Preset templates receive no environment variables.

A file can declare a `when` template that renders `true` or `false` using non-secret parameters. Use `index .Files "key"` to check for a conditional file in the Compose template. The `hostname "parameter_name"` helper validates a string parameter as a single ASCII hostname and returns it for use in server configuration.

Dry-run shows the file changes and redacts existing text on changed lines. When a preset uses a secret parameter, dry-run redacts its generated content too. Use Compose environment references for credentials when possible. A literal secret supplied with `--set` is part of the command invocation and can be visible in shell history or the process list.

Rendering errors identify the source file or the `files.<key>.path` field in the manifest. When available, the line number is relative to that template. Diagnostics omit template expressions and parameter values.
