<p align="center">
  <a href="https://locker-room-tools.github.io/RDT-GO/">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="assets/brand/rdt-lockup-dark.svg">
      <img src="assets/brand/rdt-lockup.svg" width="265" alt="RDT Go">
    </picture>
  </a>
</p>

<p align="center">Build and preview Docker Compose projects from the terminal.</p>

Choose a preset for a service like Redis or Postgres. Use `--dry-run` to see the changes before RDT writes any files. Validate the result with Docker Compose.

[Documentation](https://locker-room-tools.github.io/RDT-GO/docs/) · [Install](#install) · [Preview a stack](#preview-a-stack-in-the-terminal) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md)

## Install

<img align="right" width="48" height="48" alt="" src="assets/brand/rdt-mascot.svg">

Use the [installation wizard](https://locker-room-tools.github.io/RDT-GO/docs/#get-started) for Linux, macOS, or Windows to install `rdt` and choose the optional MCP adapter and local gRPC server.

The [manual installation guide](https://locker-room-tools.github.io/RDT-GO/docs/install/) covers selecting a release archive, verifying its checksum, and adding RDT to your PATH.

See [GitHub Releases](https://github.com/Locker-Room-Tools/RDT-GO/releases) for version history and downloads.

## Preview a stack in the terminal

Download [events.yaml](examples/bundles/events.yaml) into an empty directory and run `rdt` there. Press `s` for the stack builder, then `o`, type `events.yaml` and press Enter. Press uppercase `P` and select the `local` profile.

```text
Stack builder · v2 · Named instances · local

1. events (kafka)
2. events-ui (kafka-ui)
3. cache (redis)
4. sessions (valkey)
```

Press `g` to see which broker Kafka UI uses. Press Esc to return, then `p` to preview the Compose changes. Press `f` to list files and Enter to inspect a diff.

Esc takes you back one screen at a time. In the builder, `w` saves an edited copy with all profiles. The original bundle stays untouched.

To preview the same stack from the command line, run the following command in that directory.

```sh
rdt add --bundle events.yaml --profile local --dry-run
```

See the [bundle guide](docs/guide/bundles.md#build-a-stack-in-the-terminal) for editing, applying and verifying a project.

## Build from source

```sh
make build
./bin/rdt preset list
./bin/rdt add redis --dry-run
```

The same commands work as `rdt preset list` and `rdt add redis --dry-run` after installation. Preset discovery, previews, and file generation work without Docker. The `rdt compose check` command uses Docker Compose to validate a project.

To generate a Compose file without a local SQLite history entry, run `rdt add redis --no-history`. The resulting project works with Docker Compose on its own. See [history and undo](docs/guide/history.md#generate-without-history) for the trade-offs.

To create a catalog from scratch, [build and test a linked pair](docs/guide/preset-authoring.md#build-and-test-a-linked-pair) with offline checks for CI.

To try a named stack with your own presets, see the [local catalog example](examples/local-stack/stack.yaml) and [authoring guide](docs/guide/preset-authoring.md#named-instances-in-a-local-catalog). It links a Redis client to one of two named servers and uses a profile to select the internal port.

## Documentation

Read the [user guides](https://locker-room-tools.github.io/RDT-GO/) for Compose workflows, the preset catalog, custom presets, and JSON, MCP, and gRPC integrations.

See the [development guide](docs/development.md) for local checks and releases, and [architecture decisions](docs/adrs/) for decisions that affect the project.

## Repository layout

| Path | Contents |
| --- | --- |
| [`cmd/`](cmd/) | Entry points for `rdt`, `rdt-mcp`, and `rdt-grpc` |
| [`internal/`](internal/) | Project edits, preset engine, embedded catalog, and generated gRPC bindings |
| [`api/`](api/) | Public v1 Protobuf contract |
| [`docs/`](docs/) | User guides, contributor docs, decisions, and release notes |
| [`examples/`](examples/) | Runnable Compose and custom preset examples |
| [`integration/`](integration/), [`scripts/`](scripts/) | Runtime tests, smoke checks, and release packaging |
| [`openspec/`](openspec/), [`experiments/`](experiments/) | Feature specifications and integration pilots |

## License

Code is licensed under [MIT](LICENSE). All rights reserved for [LRT artwork](ASSETS.md).
