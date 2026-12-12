param(
    [switch]$Mcp,
    [switch]$Grpc,
    [switch]$NonInteractive,
    [string]$Version,
    [string]$BinDir,
    [ValidateSet('rdt', 'rdt-mcp', 'rdt-grpc', 'all')]
    [string]$Uninstall
)

$ErrorActionPreference = 'Stop'

function Confirm-Component([string]$Component) {
    while ($true) {
        switch ((Read-Host "Install ${Component}? [y/N]").Trim()) {
            { $_ -in 'y', 'yes' } { return $true }
            { $_ -in '', 'n', 'no' } { return $false }
        }
    }
}

function Get-UninstallItem([string]$Path) {
    try {
        Get-Item -LiteralPath $Path -Force
    } catch [System.Management.Automation.ItemNotFoundException] {
        return
    }
}

function Remove-PortableFile([string]$Path) {
    $item = Get-UninstallItem $Path
    if (!$item) { return }
    if ($item.PSIsContainer -or ($item.Attributes -band [System.IO.FileAttributes]::ReparsePoint)) {
        throw "Cannot remove '${Path}': expected a regular file."
    }
    try {
        if ($item.Name -eq 'rdt.proto') {
            # Keep the hashes of shipped contracts so older installs can be removed.
            $knownContracts = @(
                '53017171a8331a9d16883b5ca3e92d4e734d5efb1a62e8c21d919178b951b06f'
                '4be0116ad205078bd09d8ee8ddb3e20510ec813b1c09250af6ac13334897e940'
                '0f22c522716fb2768b05c1d329e1a36fc49a994d7a27f6997d537cf805c801f6'
            )
            # The CLI can launch Windows PowerShell from a PowerShell 7 session.
            # Hash through .NET so uninstall does not require cmdlet autoloading.
            $stream = [System.IO.File]::OpenRead($Path)
            try {
                $sha256 = [System.Security.Cryptography.SHA256]::Create()
                try {
                    $digest = [System.BitConverter]::ToString($sha256.ComputeHash($stream)).Replace('-', '')
                } finally {
                    $sha256.Dispose()
                }
            } finally {
                $stream.Dispose()
            }
            if ($digest -notin $knownContracts) {
                throw 'Expected an unmodified RDT release contract.'
            }
        }
        [System.IO.File]::Delete($Path)
    } catch {
        throw "Cannot remove '${Path}': $($_.Exception.Message)"
    }
}

function Invoke-RdtUninstall([string]$Component, [string]$Directory) {
    $item = Get-UninstallItem $Directory
    if (!$item) {
        Write-Output "No RDT installation found in $Directory."
        return
    }
    if (!$item.PSIsContainer) { throw "Cannot access directory '$Directory'." }

    $lock = Join-Path $Directory '.rdt-install'
    New-Item -ItemType Directory -Path $lock | Out-Null
    try {
        $executables = 'rdt.exe', 'rdt-mcp.exe', 'rdt-grpc.exe'
        $selected = if ($Component -eq 'all') { $executables } else { "$Component.exe" }
        $failures = @()
        foreach ($name in $selected) {
            try {
                Remove-PortableFile (Join-Path $Directory $name)
                if ($name -eq 'rdt-grpc.exe' -and !(Get-UninstallItem (Join-Path $Directory 'rdt-grpc'))) {
                    Remove-PortableFile (Join-Path $Directory 'rdt.proto')
                }
            } catch {
                $failures += $_.Exception.Message
            }
        }

        $remaining = $executables + ('rdt', 'rdt-mcp', 'rdt-grpc') | Where-Object { Get-UninstallItem (Join-Path $Directory $_) }
        if (!$remaining) {
            foreach ($name in 'rdt-LICENSE.txt', 'rdt-THIRD-PARTY-NOTICES.txt') {
                try {
                    Remove-PortableFile (Join-Path $Directory $name)
                } catch {
                    $failures += $_.Exception.Message
                }
            }
        }
        if ($failures.Count) {
            throw (($failures -join "`n") + "`nClose any RDT processes that are locking files and resolve the errors above. Retry with install.ps1 -Uninstall $Component. Use the same -BinDir if specified.")
        }
        Write-Output "RDT uninstall complete in $Directory."
    } finally {
        [System.IO.Directory]::Delete($lock)
    }
}

if ($env:OS -ne 'Windows_NT') {
    throw 'This script supports Windows. On Linux and macOS, use install.sh.'
}
if (!$BinDir) {
    if ($Uninstall -and ($PSBoundParameters.ContainsKey('BinDir') -or !$env:LOCALAPPDATA)) {
        throw 'Set LOCALAPPDATA or specify a nonempty -BinDir.'
    }
    $BinDir = Join-Path $env:LOCALAPPDATA 'RDT\bin'
}
if ($Uninstall) {
    if ($Mcp -or $Grpc -or $NonInteractive -or $PSBoundParameters.ContainsKey('Version')) {
        throw '-Uninstall accepts only -BinDir.'
    }
    $provider = $null
    $drive = $null
    $BinDir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($BinDir, [ref]$provider, [ref]$drive)
    if ($provider.Name -ne 'FileSystem') { throw '-BinDir must be a filesystem path.' }
    Invoke-RdtUninstall $Uninstall $BinDir
    return
}
switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()) {
    X64 { $platforms = 'windows-x86_64', 'windows-amd64' }
    Arm64 { $platforms = 'windows-arm64' }
    default { throw 'RDT requires an x86_64 or arm64 Windows system.' }
}
$BinDir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($BinDir)

if (!$NonInteractive -and !$Mcp -and !$Grpc -and ![Console]::IsInputRedirected) {
    Write-Host 'RDT CLI will be installed. Choose optional components.'
    $Mcp = Confirm-Component 'the MCP adapter (rdt-mcp)'
    $Grpc = Confirm-Component 'the local gRPC server (rdt-grpc)'
}

$repo = 'Locker-Room-Tools/RDT-GO'
if (!$Version) {
    $latest = Invoke-RestMethod -UseBasicParsing -Uri "https://api.github.com/repos/$repo/releases/latest"
    $Version = $latest.tag_name
}
if ($Version -cnotmatch '\Av[0-9]+\.[0-9]+\.[0-9]+\z') {
    throw 'Expected a release version of the form vX.Y.Z.'
}
$releaseUrl = "https://github.com/$repo/releases/download/$Version"
$scratch = Join-Path ([System.IO.Path]::GetTempPath()) "rdt-install-$([guid]::NewGuid())"
$stage = $null
$installed = @()
$complete = $false

New-Item -ItemType Directory -Path $scratch | Out-Null
try {
    $sums = Join-Path $scratch 'SHA256SUMS'
    Invoke-WebRequest -UseBasicParsing -Uri "$releaseUrl/SHA256SUMS" -OutFile $sums
    $checksum = $null
    foreach ($platform in $platforms) {
        $base = "rdt-$Version-$platform"
        $archive = "$base.zip"
        $escapedName = [regex]::Escape($archive)
        $records = @(Select-String -LiteralPath $sums -Pattern "^([0-9a-fA-F]{64})\s+(?:\./)?${escapedName}$")
        if ($records.Count -gt 1) {
            throw "Duplicate checksums for $archive."
        }
        if ($records.Count -eq 1) {
            $checksum = $records[0].Matches[0].Groups[1].Value
            break
        }
    }
    if (!$checksum) {
        throw "No checksum found for $($platforms -join ' or ')."
    }

    Write-Host "Downloading $archive."
    $archivePath = Join-Path $scratch $archive
    Invoke-WebRequest -UseBasicParsing -Uri "$releaseUrl/$archive" -OutFile $archivePath
    if ((Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash -ne $checksum) {
        throw "Checksum verification failed for $archive."
    }

    [System.IO.Directory]::CreateDirectory($BinDir) | Out-Null
    $lock = Join-Path $BinDir '.rdt-install'
    New-Item -ItemType Directory -Path $lock | Out-Null
    $stage = $lock
    $files = [ordered]@{
        'rdt.exe' = 'rdt.exe'
        'rdt-LICENSE.txt' = 'LICENSE'
        'rdt-THIRD-PARTY-NOTICES.txt' = 'THIRD-PARTY-NOTICES.txt'
    }
    if ($Mcp) { $files['rdt-mcp.exe'] = 'rdt-mcp.exe' }
    if ($Grpc) {
        $files['rdt-grpc.exe'] = 'rdt-grpc.exe'
        $files['rdt.proto'] = 'rdt.proto'
    }

    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zip = [System.IO.Compression.ZipFile]::OpenRead($archivePath)
    $toInstall = @()
    try {
        foreach ($name in $files.Keys) {
            $member = $files[$name]
            $entry = $zip.GetEntry("$base/$member")
            if (!$entry -or $entry.Length -eq 0) {
                throw "The archive is missing $member or the file is empty."
            }
            $stagedFile = Join-Path $stage $name
            [System.IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $stagedFile)
            $target = Join-Path $BinDir $name
            $existing = Get-Item -LiteralPath $target -Force -ErrorAction SilentlyContinue
            if (!$existing) {
                $toInstall += $name
            } elseif ($existing.PSIsContainer -or
                ($existing.Attributes -band [System.IO.FileAttributes]::ReparsePoint) -or
                (Get-FileHash -LiteralPath $stagedFile).Hash -ne (Get-FileHash -LiteralPath $target).Hash) {
                throw "$target already exists with different contents. Choose another -BinDir."
            }
        }
    } finally {
        $zip.Dispose()
    }

    foreach ($name in $toInstall) {
        $target = Join-Path $BinDir $name
        [System.IO.File]::Move((Join-Path $stage $name), $target)
        $installed += $target
    }
    Write-Host "RDT $Version is ready in $BinDir."
    if (($env:Path -split ';') -notcontains $BinDir) {
        Write-Host "Add $BinDir to PATH to run RDT by name."
    }
    $complete = $true
} finally {
    if (!$complete) {
        foreach ($target in $installed) {
            Remove-Item -LiteralPath $target -Force -ErrorAction SilentlyContinue
        }
    }
    if ($stage) {
        Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction SilentlyContinue
    }
    Remove-Item -LiteralPath $scratch -Recurse -Force -ErrorAction SilentlyContinue
}
