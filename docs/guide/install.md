---
title: Manual installation
---

# Manual installation

[Documentation home](../index.md)

The [installation wizard](../index.md#get-started) can select and verify the archive for you. The steps below install the same release files by hand. Each archive contains the `rdt` CLI, the optional `rdt-mcp` adapter and `rdt-grpc` server, and the license and third-party notices.

## Choose an archive

Open [GitHub Releases](https://github.com/Locker-Room-Tools/RDT-GO/releases) and choose a version. Download the archive for your system and the `SHA256SUMS` file from the same release.

| Operating system | Intel or AMD 64-bit | ARM64 |
| --- | --- | --- |
| Linux | `linux-amd64.tar.gz` | `linux-arm64.tar.gz` |
| macOS | `darwin-amd64.tar.gz` | `darwin-arm64.tar.gz` |
| Windows | `windows-x86_64.zip` (`windows-amd64.zip` in v0.1.0) | `windows-arm64.zip` |

On Linux or macOS, run `uname -m` to see the architecture. On Windows, run `[System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture` in PowerShell. On macOS, Apple silicon uses the `darwin-arm64` archive.

## Linux and macOS

Run the following commands in an empty download directory. This example uses `v0.1.0` for macOS on Apple silicon. Change `version` and `platform` to match the release asset you chose.

```sh
version=v0.1.0
platform=darwin-arm64
package="rdt-$version-$platform"
archive="$package.tar.gz"
release="https://github.com/Locker-Room-Tools/RDT-GO/releases/download/$version"
curl -fLO "$release/$archive"
curl -fLO "$release/SHA256SUMS"
```

Check the checksum for the downloaded archive. Continue when the tool prints `OK`.

```sh
awk -v file="$archive" '$2 == file || $2 == "./" file' SHA256SUMS > archive.sha256
if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -c archive.sha256
else
    shasum -a 256 -c archive.sha256
fi
```

Extract the archive and copy the CLI and its notices into `~/.local/bin`, the wizard's default install directory.

```sh
tar -xzf "$archive"
bin="$HOME/.local/bin"
mkdir -p "$bin"
install -m 755 "$package/rdt" "$bin/rdt"
install -m 644 "$package/LICENSE" "$bin/rdt-LICENSE.txt"
install -m 644 "$package/THIRD-PARTY-NOTICES.txt" "$bin/rdt-THIRD-PARTY-NOTICES.txt"
```

Run the command for each optional component you want. Copy the Protobuf contract with gRPC if you plan to generate client bindings.

```sh
install -m 755 "$package/rdt-mcp" "$bin/rdt-mcp"
install -m 755 "$package/rdt-grpc" "$bin/rdt-grpc"
install -m 644 "$package/rdt.proto" "$bin/rdt.proto"
```

Add the directory to your current terminal's PATH and verify the installation.

```sh
export PATH="$HOME/.local/bin:$PATH"
rdt --version
rdt preset list
```

To keep the PATH entry in new terminals, put the `export` line in your shell startup file, such as `~/.zshrc` for Zsh or `~/.bashrc` for Bash.

## Windows PowerShell

Run the following commands in an empty download directory. This example uses the Windows x86-64 asset from `v0.1.0`. Change `$version` and `$platform` to match the release asset you chose.

```powershell
$version = 'v0.1.0'
$platform = 'windows-amd64'
$package = "rdt-$version-$platform"
$archive = "$package.zip"
$release = "https://github.com/Locker-Room-Tools/RDT-GO/releases/download/$version"
Invoke-WebRequest -UseBasicParsing -Uri "$release/$archive" -OutFile $archive
Invoke-WebRequest -UseBasicParsing -Uri "$release/SHA256SUMS" -OutFile 'SHA256SUMS'
```

Check the downloaded ZIP against its entry in `SHA256SUMS`. Continue if verification succeeds.

```powershell
$escapedName = [regex]::Escape($archive)
$records = @(Select-String -LiteralPath 'SHA256SUMS' -Pattern "^([0-9a-f]{64})\s+(?:\./)?${escapedName}$")
if ($records.Count -ne 1 -or
    (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $records[0].Matches[0].Groups[1].Value) {
    throw "Checksum verification failed for $archive."
}
```

Extract the archive and copy the CLI and its notices into `%LOCALAPPDATA%\RDT\bin`, the wizard's default install directory.

```powershell
Expand-Archive -LiteralPath $archive -DestinationPath .
$bin = Join-Path $env:LOCALAPPDATA 'RDT\bin'
New-Item -ItemType Directory -Force -Path $bin | Out-Null
Copy-Item -LiteralPath (Join-Path $package 'rdt.exe') -Destination $bin
Copy-Item -LiteralPath (Join-Path $package 'LICENSE') -Destination (Join-Path $bin 'rdt-LICENSE.txt')
Copy-Item -LiteralPath (Join-Path $package 'THIRD-PARTY-NOTICES.txt') -Destination (Join-Path $bin 'rdt-THIRD-PARTY-NOTICES.txt')
```

Run the command for each optional component you want. Copy the Protobuf contract with gRPC if you plan to generate client bindings.

```powershell
Copy-Item -LiteralPath (Join-Path $package 'rdt-mcp.exe') -Destination $bin
Copy-Item -LiteralPath (Join-Path $package 'rdt-grpc.exe') -Destination $bin
Copy-Item -LiteralPath (Join-Path $package 'rdt.proto') -Destination $bin
```

Add the directory to your current PowerShell session's PATH and verify the installation.

```powershell
$env:Path = "$bin;$env:Path"
rdt.exe --version
rdt.exe preset list
```

To keep the PATH entry in new terminals, add `%LOCALAPPDATA%\RDT\bin` to your user `Path` under **Edit environment variables for your account**, then open a new terminal.

## Enable shell completion

Run the command for your shell after adding `rdt` to your PATH.

```bash
# Bash
rdt completion bash > "$HOME/.rdt-completion.bash"
source "$HOME/.rdt-completion.bash"
```

```zsh
# Zsh
autoload -Uz compinit && compinit
source <(rdt completion zsh)
```

```fish
rdt completion fish | source
```

```powershell
rdt completion powershell | Out-String | Invoke-Expression
```

To load completions in new sessions, add the Bash `source` line or the commands for your shell to its startup file. To complete a preset from a local catalog, type `rdt add  --preset-dir ./presets`, put the cursor in the gap after `add`, and press Tab.

## Update a portable installation

If you installed an earlier release, download and verify v0.3.0 and replace the installed binaries once using the manual steps above. This release adds the update command for future portable upgrades.

```sh
rdt update --check
rdt update
```

`--check` reports the installed version, the latest stable GitHub release, and the archive for the running executable's operating system and architecture. Use `rdt --json update --check` for JSON output.

Run `rdt update` and choose `y` to install, press Enter to defer, or choose `s` to skip that release. A skip is saved for your user account. Future checks report that release as skipped, and a newer release is offered normally. Run `rdt update --yes` to approve the latest release explicitly, including one you previously skipped. Use `rdt --json update --yes` for scripted installs. Apply updates only from stable release builds and use your package manager to upgrade installations it manages.

Run the portable updater from the extracted `rdt-vX.Y.Z-<platform>` archive directory with its notices, or from the directory where you installed the executables and `rdt-LICENSE.txt` and `rdt-THIRD-PARTY-NOTICES.txt`. This includes the wizard's default bin directory and custom bin directories with those notices. The updater replaces `rdt` and the RDT companion executables already present in the same directory. It preserves project files, configuration, notices, and local `rdt.proto` copies. Extract those supporting files separately if you need the copies shipped with the new release.

The updater obtains release metadata over HTTPS from the official GitHub repository, compares the downloaded archive against the release's `SHA256SUMS`, and also checks GitHub's asset digests when available. After a successful update, it keeps the previous version's executables in a `.rdt-backup-*` directory beside the installation and removes older update backups. Keep the latest backup until you have verified the new version. A failed replacement leaves older backups available for recovery.

If an older backup contains unexpected files or cannot be removed, the update still succeeds and reports a warning. In JSON, the warning appears as `backup_cleanup_warning` alongside `backup_directory`. A later successful update retries cleanup. On Windows, close other RDT processes before applying an update so they can be replaced and older executables can be removed.

If an interrupted update leaves a `.rdt-install` directory, first make sure no installer, uninstaller, or updater is running. If it contains a `backup.txt` file, that file names the backup directory for this attempt. Close RDT processes and copy any executables in that backup back into the installation directory. Remove the stale `.rdt-install` directory after recovery, then rerun the update. If the download was interrupted, remove the stale lock and retry.

The current Windows ZIP layout can support a WinGet package using `InstallerType: zip`, `NestedInstallerType: portable`, and an `InstallerSha256` for each architecture. WinGet can expose multiple executables from the same package through `NestedInstallerFiles`, so a single package could install all three commands. The wizard remains the option for selecting which companions to install. [WinGet ZIP installer specification](https://github.com/microsoft/winget-cli/blob/master/doc/specs/%23140%20-%20ZIP%20Support.md)

## Uninstall

Use `rdt uninstall` for installations made with the RDT shell or PowerShell installer. Choose `rdt` for the CLI, `rdt-mcp` for the MCP adapter, `rdt-grpc` for the gRPC server, or `all` for the full installation. Use these names on Windows as well.

```sh
rdt uninstall rdt-grpc
rdt uninstall all --bin-dir "$HOME/tools/rdt/bin"
```

By default, the command uses `~/.local/bin` on Linux and macOS or `%LOCALAPPDATA%\RDT\bin` on Windows. Pass `--bin-dir` to target the directory supplied at installation. After removing the last gRPC executable, the uninstaller removes `rdt.proto` if its checksum matches a shipped RDT contract. It reports and preserves modified or unrecognized copies. The license and third-party notices stay while any RDT executable remains, including executables for the other platform. Compose projects, user configuration, unrelated files, the bin directory, and your PATH are preserved.

The portable installers identify binaries and notices by their installed filenames. If you have reused one of those names for a different file in the same directory, move it before running uninstall.

Use the current standalone installer script if the CLI has already been removed or its version predates `rdt uninstall`. Run the following from the directory where you saved the script and omit the bin directory option to use the default. [Shell installer](https://raw.githubusercontent.com/Locker-Room-Tools/RDT-GO/main/scripts/install.sh) · [PowerShell installer](https://raw.githubusercontent.com/Locker-Room-Tools/RDT-GO/main/scripts/install.ps1)

```sh
sh install.sh --uninstall all --bin-dir "$HOME/tools/rdt/bin"
```

```powershell
& .\install.ps1 -Uninstall all -BinDir "$env:USERPROFILE\tools\rdt\bin"
```

Windows can lock an executable while it is running, including the CLI during `rdt uninstall`. The uninstaller reports the path if it cannot remove a file. Stop the affected processes, then retry with `install.ps1 -Uninstall` using the same selection and bin directory. It is safe to retry after earlier files have been removed.

## Try RDT

Run `rdt add redis --dry-run` from your Compose project directory to preview file changes. Follow the [Compose workflows guide](compose.md) for additional commands or the [integration guide](integrations.md) to configure MCP or gRPC.
