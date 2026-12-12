---
title: RDT Go documentation
---

# RDT Go documentation

RDT is a Go CLI for generating, previewing, and validating Docker Compose projects. It ships 35 presets for services such as Redis, Postgres, and Nginx.

## Get started

The installation wizard installs `rdt` and asks whether to add the MCP adapter or the local gRPC server. It downloads the latest stable archive for your system from GitHub Releases and verifies it against the release's `SHA256SUMS`.

### Linux and macOS

```sh
curl -fsSLo install.sh https://raw.githubusercontent.com/Locker-Room-Tools/RDT-GO/main/scripts/install.sh && sh install.sh
```

The default destination is `~/.local/bin`.

### Windows PowerShell

```powershell
& ([scriptblock]::Create((irm -UseBasicParsing 'https://raw.githubusercontent.com/Locker-Room-Tools/RDT-GO/main/scripts/install.ps1')))
```

The default destination is `%LOCALAPPDATA%\RDT\bin`.

### Unattended installation

Pass `--mcp` or `--grpc` in the shell, or `-Mcp` or `-Grpc` in PowerShell, to skip the wizard and add those components. To install only the CLI without prompts, use `--non-interactive` or `-NonInteractive`.

```sh
sh install.sh --mcp --grpc
```

```powershell
& ([scriptblock]::Create((irm -UseBasicParsing 'https://raw.githubusercontent.com/Locker-Room-Tools/RDT-GO/main/scripts/install.ps1'))) -Mcp -Grpc
```

### After installation

The wizard prints the destination. Add it to your PATH if needed and see [Integrations](guide/integrations.md) for how to configure the MCP client or start gRPC. To install into a different directory or pin a release, pass `--bin-dir` and `--version` in the shell or `-BinDir` and `-Version` in PowerShell.

Follow the [manual installation guide](guide/install.md) for release archive downloads and commands for your system. You can also [build from source](https://github.com/Locker-Room-Tools/RDT-GO#build-from-source).

See [Uninstall](guide/install.md#uninstall) to remove a single portable component or the full installation.

Run these commands in a directory where you want to generate or update `compose.yaml`.

```sh
rdt --version
rdt preset show redis
rdt add redis --dry-run
rdt add redis
```

Use `rdt add --help` for examples. The [terminal summary](guide/compose.md#read-the-result-of-an-add) shows the generated files, required variable names and a suggested next step.

Preset discovery, previews, and file generation work without Docker. With Docker Compose installed, run `rdt compose check -f compose.yaml` to validate the generated project.

## Guides

- [Compose workflows](guide/compose.md) covers adding and removing services, editing overrides, and checking Compose files.
- [Project history](guide/history.md) shows how to inspect and remove the local operation journal.
- [Preset bundles](guide/bundles.md) shows how to preview and apply an editable stack.
- [Preset catalog](guide/presets.md) lists the built-in presets and their service requirements.
- [Custom presets](guide/preset-authoring.md) explains how to write and validate manifests and templates.
- [Integrations](guide/integrations.md) covers JSON output, the MCP adapter, and the local gRPC preview server.

[Source repository](https://github.com/Locker-Room-Tools/RDT-GO)
