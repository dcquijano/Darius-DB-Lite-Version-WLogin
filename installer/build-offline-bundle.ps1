<#
.SYNOPSIS
  Packages an offline all-in-one Darius DB installation bundle (portable USB/ZIP pack
  and optional Inno Setup single-file offline installer) for air-gapped Windows PCs.
  Created by Darius Cumpio - v0.1.6 (MIT License)

.EXAMPLE
  # Preview what will be downloaded & bundled (no large downloads):
  powershell -ExecutionPolicy Bypass -File installer\build-offline-bundle.ps1 -Preset full -DryRun

.EXAMPLE
  # Build a full offline ZIP pack + Inno Setup offline .exe (if ISCC.exe is installed):
  powershell -ExecutionPolicy Bypass -File installer\build-offline-bundle.ps1 -Preset full -BuildInnoSetup

.EXAMPLE
  # Build a smaller Web + MariaDB offline pack (Apache, PHP, MariaDB, Mailpit + VC++ & WebView2):
  powershell -ExecutionPolicy Bypass -File installer\build-offline-bundle.ps1 -Preset web
#>
param(
    [ValidateSet("full", "web", "databases", "custom")]
    [string]$Preset = "full",
    [string[]]$Engines = @(),
    [string[]]$Prereqs = @("webview2", "vcredist", "localdb"),
    [string]$OutputDir = "",
    [string]$CacheDir = "",
    [switch]$SkipCoreBuild,
    [switch]$BuildInnoSetup,
    [switch]$NoZip,
    [switch]$DryRun
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$RepoRoot = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
$Version = "0.1.6"
$wailsJson = Join-Path $RepoRoot "wails.json"
if (Test-Path $wailsJson) {
    try {
        $wj = Get-Content $wailsJson -Raw -Encoding UTF8 | ConvertFrom-Json
        if ($wj.info -and $wj.info.productVersion) {
            $Version = ([string]$wj.info.productVersion).Trim().TrimStart("v")
        }
    } catch {}
}

if (-not $OutputDir) { $OutputDir = Join-Path $RepoRoot "dist\offline" }
if (-not $CacheDir)  { $CacheDir  = Join-Path $RepoRoot "dist\offline-cache" }

# Resolve preset engine list if -Engines was not explicitly provided
$NormalizedEngines = @()
if ($Engines.Count -gt 0) {
    foreach ($item in $Engines) {
        foreach ($part in ($item -split ",")) {
            $t = $part.Trim().ToLower()
            if ($t -and $t -ne "none" -and $t -ne "lite") { $NormalizedEngines += $t }
        }
    }
} else {
    switch ($Preset) {
        "full"      { $NormalizedEngines = @("mariadb", "mysql", "postgresql", "mssql", "redis", "apache", "php", "mailpit") }
        "web"       { $NormalizedEngines = @("mariadb", "apache", "php", "mailpit") }
        "databases" { $NormalizedEngines = @("mariadb", "mysql", "postgresql", "mssql", "redis") }
        "custom"    { $NormalizedEngines = @() }
    }
}

$NormalizedPrereqs = @()
foreach ($item in $Prereqs) {
    foreach ($part in ($item -split ",")) {
        $t = $part.Trim().ToLower()
        if ($t -and $t -ne "none") { $NormalizedPrereqs += $t }
    }
}
if ($Preset -eq "web" -and -not $PSBoundParameters.ContainsKey("Prereqs")) {
    $NormalizedPrereqs = @("webview2", "vcredist")
}

# Load embedded catalog.json for authoritative latest engine versions & URLs
$catalogPath = Join-Path $RepoRoot "internal\core\catalog.json"
if (-not (Test-Path $catalogPath)) {
    throw "Catalog file not found: $catalogPath"
}
$catalog = Get-Content $catalogPath -Raw -Encoding UTF8 | ConvertFrom-Json

$PrereqSources = @{
    "webview2" = @{
        Name     = "Microsoft Edge WebView2 Evergreen Standalone (x64)"
        FileName = "MicrosoftEdgeWebView2RuntimeInstallerX64.exe"
        Url      = "https://go.microsoft.com/fwlink/?linkid=2124701"
        Magic    = "MZ"
    }
    "vcredist" = @{
        Name     = "Visual C++ 2015-2022 Redistributable (x64)"
        FileName = "vc_redist.x64.exe"
        Url      = "https://aka.ms/vs/17/release/vc_redist.x64.exe"
        Magic    = "MZ"
    }
    "localdb" = @{
        Name     = "SQL Server 2022 Express LocalDB"
        FileName = "SqlLocalDB.msi"
        Url      = "https://download.microsoft.com/download/3/8/d/38de7036-2433-4207-8eae-06e247e17b25/SqlLocalDB.msi"
        Magic    = "MSI"
    }
}

function Test-BinaryMagic([string]$Path, [string]$Magic) {
    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) { return $false }
    $fs = [System.IO.File]::OpenRead($Path)
    try {
        if ($fs.Length -lt 4) { return $false }
        $hdr = New-Object byte[] 4
        $null = $fs.Read($hdr, 0, 4)
        switch ($Magic) {
            "MZ"  { return ($hdr[0] -eq 0x4D -and $hdr[1] -eq 0x5A) }
            "MSI" { return ($hdr[0] -eq 0xD0 -and $hdr[1] -eq 0xCF -and $hdr[2] -eq 0x11 -and $hdr[3] -eq 0xE0) }
            "ZIP" { return ($hdr[0] -eq 0x50 -and $hdr[1] -eq 0x4B) }
            default { return $true }
        }
    } finally {
        $fs.Dispose()
    }
}

function Download-CachedFile([string[]]$Urls, [string]$DestPath, [string]$Magic, [string]$Label) {
    if ((Test-Path -LiteralPath $DestPath -PathType Leaf) -and (Test-BinaryMagic $DestPath $Magic)) {
        $mb = [math]::Round((Get-Item $DestPath).Length / 1MB, 1)
        Write-Host "  [cached] $Label ($mb MB)" -ForegroundColor DarkGreen
        return $true
    }
    $part = "$DestPath.part"
    Remove-Item -Force $part -ErrorAction SilentlyContinue
    $headers = @{ "User-Agent" = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) DariusDB-OfflinePackager/$Version" }
    $lastErr = $null
    foreach ($u in $Urls) {
        if (-not $u) { continue }
        try {
            Write-Host "  [download] $Label <- $u" -ForegroundColor Cyan
            Invoke-WebRequest -Uri $u -OutFile $part -Headers $headers -UseBasicParsing -MaximumRedirection 10
            if (-not (Test-BinaryMagic $part $Magic)) {
                throw "Downloaded file failed $Magic header validation (mirror may have returned HTML)"
            }
            Move-Item -Force $part $DestPath
            $mb = [math]::Round((Get-Item $DestPath).Length / 1MB, 1)
            Write-Host "  [ok] $Label ($mb MB)" -ForegroundColor Green
            return $true
        } catch {
            $lastErr = $_
            Remove-Item -Force $part -ErrorAction SilentlyContinue
            Write-Host "  [retry] Mirror failed ($($_.Exception.Message))" -ForegroundColor Yellow
        }
    }
    throw "Failed to download ${Label}: $lastErr"
}

function Get-EngineDownloadUrls([string]$EngineId, [string]$Ver, [string]$PrimaryUrl) {
    $urls = @($PrimaryUrl)
    switch ($EngineId) {
        "mariadb" {
            $urls += "https://dlm.mariadb.com/rest-api/mariadb/$Ver/mariadb-$Ver-winx64.zip"
            $urls += "https://archive.mariadb.org/mariadb-$Ver/winx64-packages/mariadb-$Ver-winx64.zip"
        }
        "mysql" {
            $parts = $Ver -split "\."
            if ($parts.Count -ge 2) {
                $majMin = "$($parts[0]).$($parts[1])"
                $urls += "https://cdn.mysql.com/archives/mysql-$majMin/mysql-$Ver-winx64.zip"
                $urls += "https://downloads.mysql.com/archives/get/p/23/file/mysql-$Ver-winx64.zip"
            }
        }
        "php" {
            if ($PrimaryUrl -like "*/downloads/releases/*" -and $PrimaryUrl -notlike "*/archives/*") {
                $urls += ($PrimaryUrl -replace "/downloads/releases/", "/downloads/releases/archives/")
            }
        }
    }
    return ($urls | Select-Object -Unique)
}

function Find-InnoSetupCompiler {
    $cmd = Get-Command iscc -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    foreach ($cand in @(
        "C:\Program Files (x86)\Inno Setup 6\ISCC.exe",
        "C:\Program Files\Inno Setup 6\ISCC.exe",
        (Join-Path $env:LOCALAPPDATA "Programs\Inno Setup 6\ISCC.exe")
    )) {
        if ($cand -and (Test-Path -LiteralPath $cand -PathType Leaf)) { return $cand }
    }
    return $null
}

Write-Host ""
Write-Host "==============================================================" -ForegroundColor Cyan
Write-Host "  Darius DB (Lite Version $Version) — Offline Bundle Packager" -ForegroundColor Cyan
Write-Host "  Preset: $Preset | Engines: $($NormalizedEngines -join ', ') | Prereqs: $($NormalizedPrereqs -join ', ')" -ForegroundColor DarkCyan
Write-Host "==============================================================" -ForegroundColor Cyan

# Build plan list
$prereqPlan = @()
foreach ($pr in $NormalizedPrereqs) {
    if (-not $PrereqSources.ContainsKey($pr)) {
        throw "Unknown prerequisite '$pr'. Supported: webview2, vcredist, localdb"
    }
    $info = $PrereqSources[$pr]
    $prereqPlan += [PSCustomObject]@{
        Id       = $pr
        Name     = $info.Name
        FileName = $info.FileName
        Url      = $info.Url
        Magic    = $info.Magic
    }
}

$enginePlan = @()
foreach ($eng in $NormalizedEngines) {
    $list = $catalog.$eng
    if (-not $list -or $list.Count -eq 0) {
        throw "No catalog entry found for engine '$eng' in $catalogPath"
    }
    $top = $list[0]
    $enginePlan += [PSCustomObject]@{
        Id       = $eng
        Version  = [string]$top.version
        FileName = "$eng-$($top.version).zip"
        Url      = [string]$top.url
        Note     = [string]$top.note
    }
}

Write-Host ""
Write-Host "Planned Prerequisites ($($prereqPlan.Count)):" -ForegroundColor Yellow
foreach ($p in $prereqPlan) {
    Write-Host ("  - {0,-10} {1,-44} {2}" -f $p.Id, $p.FileName, $p.Url)
}
Write-Host "Planned Engines ($($enginePlan.Count)):" -ForegroundColor Yellow
foreach ($e in $enginePlan) {
    Write-Host ("  - {0,-10} {1,-26} {2}" -f $e.Id, $e.FileName, $e.Url)
}

if ($DryRun) {
    $iscc = Find-InnoSetupCompiler
    Write-Host ""
    Write-Host "[DryRun] Validation succeeded. No files were downloaded or written." -ForegroundColor Green
    Write-Host "  Portable Offline ZIP target : $(Join-Path $OutputDir "DariusDB-$Version-offline-$Preset-windows-amd64.zip")"
    Write-Host "  Inno Setup compiler (ISCC)  : $(if ($iscc) { $iscc } else { 'Not installed (winget install JRSoftware.InnoSetup)' })"
    exit 0
}

# 1. Ensure core binaries + DariusDB-Setup-$Version.exe are built
$setupExe = Join-Path $RepoRoot "installer\DariusDB-Setup-$Version.exe"
$mainExe  = Join-Path $RepoRoot "build\bin\DariusDB.exe"
if (-not $SkipCoreBuild -or -not (Test-Path $setupExe) -or -not (Test-Path $mainExe)) {
    Write-Host ""
    Write-Host "==> Building core Darius DB executables & Setup Wizard..." -ForegroundColor Cyan
    & (Join-Path $RepoRoot "installer\build-all.ps1")
    if ($LASTEXITCODE -ne 0) { throw "build-all.ps1 failed" }
}

# 2. Download / verify cached prerequisites & engines
$cachePrereqs = Join-Path $CacheDir "prereqs"
$cacheEngines = Join-Path $CacheDir "engines"
New-Item -ItemType Directory -Force -Path $cachePrereqs, $cacheEngines, $OutputDir | Out-Null

Write-Host ""
Write-Host "==> Fetching Windows prerequisites into cache ($cachePrereqs)..." -ForegroundColor Cyan
foreach ($p in $prereqPlan) {
    $dest = Join-Path $cachePrereqs $p.FileName
    $null = Download-CachedFile @($p.Url) $dest $p.Magic $p.Name
}

Write-Host ""
Write-Host "==> Fetching database & web engine archives into cache ($cacheEngines)..." -ForegroundColor Cyan
$downloadedEngines = @()
foreach ($e in $enginePlan) {
    $dest = Join-Path $cacheEngines $e.FileName
    $urls = Get-EngineDownloadUrls $e.Id $e.Version $e.Url
    try {
        $null = Download-CachedFile $urls $dest "ZIP" "$($e.Id) $($e.Version)"
        $downloadedEngines += $e
    } catch {
        if ($e.Id -eq "apache") {
            Write-Host "  [warn] Apache upstream blocked automated download ($($_.Exception.Message)). Built-in Apache Lite remains available offline." -ForegroundColor Yellow
        } else {
            throw
        }
    }
}

# 3. Stage offline bundle folder
$stageDir     = Join-Path $OutputDir "stage"
$pkgDir       = Join-Path $stageDir "offline-packages"
$stagePrereqs = Join-Path $pkgDir "prereqs"
$stageEngines = Join-Path $pkgDir "engines"

Remove-Item -Recurse -Force $stageDir -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force -Path $stagePrereqs, $stageEngines | Out-Null

Copy-Item -Force $setupExe (Join-Path $stageDir "DariusDB-Setup-$Version.exe")
foreach ($doc in @("LICENSE", "README.md", "GUIDE.md")) {
    $docPath = Join-Path $RepoRoot $doc
    if (Test-Path $docPath) { Copy-Item -Force $docPath (Join-Path $stageDir $doc) }
}

$manifestPrereqs = [ordered]@{}
foreach ($p in $prereqPlan) {
    $src = Join-Path $cachePrereqs $p.FileName
    Copy-Item -Force $src (Join-Path $stagePrereqs $p.FileName)
    $manifestPrereqs[$p.Id] = @{ file = "prereqs/$($p.FileName)" }
}

$manifestEngines = [ordered]@{}
foreach ($e in $downloadedEngines) {
    $src = Join-Path $cacheEngines $e.FileName
    Copy-Item -Force $src (Join-Path $stageEngines $e.FileName)
    $manifestEngines[$e.Id] = @{
        version = $e.Version
        file    = "engines/$($e.FileName)"
    }
}

$manifest = [ordered]@{
    version = $Version
    preset  = $Preset
    created = (Get-Date -Format "yyyy-MM-ddTHH:mm:ssK")
    prereqs = $manifestPrereqs
    engines = $manifestEngines
}
$manifestJson = $manifest | ConvertTo-Json -Depth 5
[System.IO.File]::WriteAllText((Join-Path $pkgDir "manifest.json"), $manifestJson, [System.Text.UTF8Encoding]::new($false))

# Generate Inno Setup preprocessor include file so DariusDB.iss gets exact bundled versions & filenames
$innoLines = @(
    "; Auto-generated by build-offline-bundle.ps1 on $(Get-Date -Format 'yyyy-MM-dd HH:mm:ss')"
)
foreach ($p in $prereqPlan) {
    switch ($p.Id) {
        "webview2" { $innoLines += "#define HasPrereqWebView2 1"; $innoLines += "#define PrereqFile_webview2 ""$($p.FileName)""" }
        "vcredist" { $innoLines += "#define HasPrereqVCRedist 1"; $innoLines += "#define PrereqFile_vcredist ""$($p.FileName)""" }
        "localdb"  { $innoLines += "#define HasPrereqLocalDB 1";  $innoLines += "#define PrereqFile_localdb ""$($p.FileName)""" }
    }
}
foreach ($e in $downloadedEngines) {
    $innoLines += "#define EngineZip_$($e.Id) ""$($e.FileName)"""
    $innoLines += "#define EngineVer_$($e.Id) ""$($e.Version)"""
}
[System.IO.File]::WriteAllText((Join-Path $pkgDir "inno-manifest.iss"), ($innoLines -join "`r`n") + "`r`n", [System.Text.UTF8Encoding]::new($false))

$offlineReadme = @"
Darius DB (Lite Version $Version) — Offline All-in-One Installation Bundle
=========================================================================

This folder contains DariusDB-Setup-$Version.exe alongside pre-downloaded
Windows runtimes and database/web engine archives inside offline-packages\.

HOW TO INSTALL ON AN OFFLINE / AIR-GAPPED WINDOWS PC:
1. Copy this entire folder (or extract the .zip) to the target PC or USB drive.
   Keep DariusDB-Setup-$Version.exe and the offline-packages\ folder together.
2. Double-click DariusDB-Setup-$Version.exe.
3. On Step 3 (System Requirements & Database Components), Setup automatically
   detects offline-packages\, shows [Offline Ready] badges, and pre-selects
   the bundled engines & any missing Windows prerequisites.
4. Click Install — zero internet connection is required!

SILENT LAB / MASS DEPLOYMENT (PowerShell / CMD):
  .\DariusDB-Setup-$Version.exe --silent --dir="C:\DariusDB" --engines=offline --install-prereqs
"@
[System.IO.File]::WriteAllText((Join-Path $stageDir "OFFLINE_README.txt"), $offlineReadme, [System.Text.UTF8Encoding]::new($false))

# 4. Build portable offline ZIP pack (Fastest compression since engine .zips are already compressed)
if (-not $NoZip) {
    $offlineZip = Join-Path $OutputDir "DariusDB-$Version-offline-$Preset-windows-amd64.zip"
    Remove-Item -Force $offlineZip -ErrorAction SilentlyContinue
    Write-Host ""
    Write-Host "==> Creating portable offline ZIP pack: $offlineZip..." -ForegroundColor Cyan
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    [System.IO.Compression.ZipFile]::CreateFromDirectory($stageDir, $offlineZip, [System.IO.Compression.CompressionLevel]::Fastest, $false)
}

# 5. Optional: Compile single-file Inno Setup Offline Installer
if ($BuildInnoSetup) {
    $iscc = Find-InnoSetupCompiler
    $issFile = Join-Path $RepoRoot "installer\DariusDB.iss"
    if (-not $iscc) {
        Write-Host ""
        Write-Host "NOTE: Inno Setup 6 (ISCC.exe) was not found on this PC." -ForegroundColor Yellow
        Write-Host "Install it via:  winget install JRSoftware.InnoSetup" -ForegroundColor Yellow
        Write-Host "Then build the single-file offline .exe with:" -ForegroundColor Yellow
        Write-Host "  ISCC.exe /DOfflineBundle /DOfflineDir=""$pkgDir"" ""$issFile""" -ForegroundColor Cyan
    } else {
        Write-Host ""
        Write-Host "==> Compiling single-file Inno Setup Offline Installer via $iscc..." -ForegroundColor Cyan
        & $iscc "/DOfflineBundle" "/DOfflineDir=$pkgDir" $issFile
        if ($LASTEXITCODE -ne 0) { throw "ISCC.exe failed with exit code $LASTEXITCODE" }
    }
}

Write-Host ""
Write-Host "==> Offline bundle outputs:" -ForegroundColor Green
Get-ChildItem $OutputDir -File -ErrorAction SilentlyContinue |
    Select-Object Name, @{N = "SizeMB"; E = { [math]::Round($_.Length / 1MB, 2) } }, FullName |
    Format-Table -AutoSize
Write-Host "Staged offline folder ready at: $stageDir" -ForegroundColor DarkGreen
