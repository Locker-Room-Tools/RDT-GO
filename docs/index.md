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

The default destination is `~/.local/bin`. For unattended installation, use `sh install.sh --non-interactive` and add `--mcp` or `--grpc` for the components you want.

### Windows PowerShell

```powershell
& ([scriptblock]::Create((irm -UseBasicParsing 'https://raw.githubusercontent.com/Locker-Room-Tools/RDT-GO/main/scripts/install.ps1')))
```

The default destination is `%LOCALAPPDATA%\RDT\bin`. For unattended installation, pass `-NonInteractive` and add `-Mcp` or `-Grpc` for the components you want.

### After installation

The wizard prints the destination. Add it to your PATH if needed and see [Integrations](guide/integrations.md) for how to configure the MCP client or start gRPC. To install into a different directory or pin a release, pass `--bin-dir` and `--version` in the shell or `-BinDir` and `-Version` in PowerShell.

For manual installation, download the archive for your OS and CPU from [GitHub Releases](https://github.com/Locker-Room-Tools/RDT-GO/releases). You can also [build from source](https://github.com/Locker-Room-Tools/RDT-GO#build-from-source).

Run these commands in a directory where you want to generate or update `compose.yaml`.

```sh
rdt --version
rdt preset show redis
rdt add redis --dry-run
rdt add redis
```

Preset discovery, previews, and file generation work without Docker. With Docker Compose installed, run `rdt compose check -f compose.yaml` to validate the generated project.

## Guides

- [Compose workflows](guide/compose.md) covers adding and removing services, editing overrides, and checking Compose files.
- [Preset catalog](guide/presets.md) lists the built-in presets and their service requirements.
- [Custom presets](guide/preset-authoring.md) explains how to write and validate manifests and templates.
- [Integrations](guide/integrations.md) covers JSON output, the MCP adapter, and the local gRPC preview server.

[Source repository](https://github.com/Locker-Room-Tools/RDT-GO)
