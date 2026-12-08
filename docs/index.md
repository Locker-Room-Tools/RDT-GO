---
title: RDT Go documentation
---

# RDT Go documentation

RDT is a Go CLI for generating, previewing, and validating Docker Compose projects. It ships 35 presets for services such as Redis, Postgres, and Nginx.

## Get started

Download the archive for your operating system and CPU architecture from [GitHub Releases](https://github.com/Locker-Room-Tools/RDT-GO/releases). Verify it against the release's `SHA256SUMS`, extract it, and put `rdt` (or `rdt.exe` on Windows) on your PATH. You can also [build from source](https://github.com/Locker-Room-Tools/RDT-GO#build-from-source).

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
