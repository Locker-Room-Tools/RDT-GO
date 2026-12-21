---
title: Quick start
---

# RDT Go documentation

RDT is a Go CLI for generating, previewing, and validating Docker Compose projects. It ships 35 presets for services such as Redis, Postgres, and Nginx.

## Get started

[Review the installer](guide/install.md) before running it. The script checks the latest stable archive against the release’s `SHA256SUMS`. Choose the MCP adapter for agent access or the CLI alone for scripts.

<span id="linux-and-macos"></span>
<span id="windows-powershell"></span>
<div id="guide-install">

Run the installer without flags to choose components in the wizard.

**Linux and macOS**

```sh
curl -fsSLo install.sh https://raw.githubusercontent.com/Locker-Room-Tools/RDT-GO/main/scripts/install.sh && sh install.sh
```

The default destination is `~/.local/bin`.

**Windows PowerShell**

```powershell
& ([scriptblock]::Create((irm -UseBasicParsing 'https://raw.githubusercontent.com/Locker-Room-Tools/RDT-GO/main/scripts/install.ps1')))
```

The default destination is `%LOCALAPPDATA%\RDT\bin`.

</div>

<details id="unattended-installation">
<summary>Installer flags and gRPC</summary>

Pass `--mcp` or `--grpc` in the shell, or `-Mcp` or `-Grpc` in PowerShell, to skip the wizard and add those components. To install only the CLI without prompts, use `--non-interactive` or `-NonInteractive`.

```sh
sh install.sh --mcp --grpc
```

```powershell
& ([scriptblock]::Create((irm -UseBasicParsing 'https://raw.githubusercontent.com/Locker-Room-Tools/RDT-GO/main/scripts/install.ps1'))) -Mcp -Grpc
```

</details>

<details id="after-installation">
<summary>PATH, manual installation and removal</summary>

Add the printed destination to your PATH if needed and see [Integrations](guide/integrations.md) for how to configure the MCP client or start gRPC. To install into a different directory or pin a release, pass `--bin-dir` and `--version` in the shell or `-BinDir` and `-Version` in PowerShell.

Follow the [manual installation guide](guide/install.md) for release archive downloads and commands for your system. You can also [build from source](https://github.com/Locker-Room-Tools/RDT-GO#build-from-source).

See [Uninstall](guide/install.md#uninstall) to remove a single portable component or the full installation.

</details>

## Preview a service

Run the preview in your project directory. Docker is optional for this step.

<div id="guide-service">

```sh
rdt --version
rdt preset show redis
rdt add redis --dry-run
```

</div>

Only remove `--dry-run` when you are ready to write changes.

Use `rdt add --help` for examples. The [terminal summary](guide/compose.md#read-the-result-of-an-add) shows the generated files, required variable names and a suggested next step.

Preset discovery, previews, and file generation work without Docker. With Docker Compose installed, run `rdt compose check -f compose.yaml` to validate the generated project.

## Connect your tools

<div id="guide-integration">

[Configure the MCP adapter](guide/integrations.md#use-the-mcp-adapter) with absolute paths or check a preset in a script with `rdt --json preset validate postgres --set port=5433`.

</div>

<details>
<summary>Troubleshooting</summary>

Reopen your terminal after changing PATH. If the adapter is missing, install the MCP component and verify both paths. For validation errors, check the preset name and parameters with `rdt preset show`.

</details>

## Guides

- [Compose workflows](guide/compose.md) covers adding and removing services, editing overrides, and checking Compose files.
- [Project history](guide/history.md) shows how to inspect and remove the local operation journal.
- [Preset bundles](guide/bundles.md) shows how to preview and apply an editable stack.
- [Preset catalog](guide/presets.md) lists the built-in presets and their service requirements.
- [Custom presets](guide/preset-authoring.md) explains how to write and validate manifests and templates.
- [Integrations](guide/integrations.md) covers JSON output, the MCP adapter, and the local gRPC preview server.

[Source repository](https://github.com/Locker-Room-Tools/RDT-GO)
