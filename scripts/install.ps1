param(
    [switch]$Mcp,
    [switch]$Grpc,
    [switch]$NonInteractive,
    [string]$Version,
    [string]$BinDir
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

function Get-ComponentFromEnvironment([string]$Name, [string]$Value) {
    switch -CaseSensitive ($Value) {
        { $_ -cin '', '0', 'false' } { return $false }
        { $_ -cin '1', 'true' } { return $true }
        default { throw "$Name must be 0, 1, false, or true." }
    }
}

if ($env:OS -ne 'Windows_NT') {
    throw 'This script supports Windows. On Linux and macOS, use install.sh.'
}
switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()) {
    X64 { $platforms = 'windows-x86_64', 'windows-amd64' }
    Arm64 { $platforms = 'windows-arm64' }
    default { throw 'RDT requires an x86_64 or arm64 Windows system.' }
}
if (!$BinDir) {
    $BinDir = Join-Path $env:LOCALAPPDATA 'RDT\bin'
}
$BinDir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($BinDir)

$hasMcpFlag = $PSBoundParameters.ContainsKey('Mcp')
$hasGrpcFlag = $PSBoundParameters.ContainsKey('Grpc')
if ($NonInteractive -or $hasMcpFlag -or $hasGrpcFlag) {
    if (!$hasMcpFlag) { $Mcp = Get-ComponentFromEnvironment 'RDT_INSTALL_MCP' $env:RDT_INSTALL_MCP }
    if (!$hasGrpcFlag) { $Grpc = Get-ComponentFromEnvironment 'RDT_INSTALL_GRPC' $env:RDT_INSTALL_GRPC }
} elseif (![Console]::IsInputRedirected) {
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
