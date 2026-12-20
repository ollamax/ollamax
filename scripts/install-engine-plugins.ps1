# Install llama.cpp engine plugins into the Ollamax user plugin directory.
#
# Usage:
#   powershell -ExecutionPolicy Bypass -File scripts\install-engine-plugins.ps1
#   powershell -ExecutionPolicy Bypass -File scripts\install-engine-plugins.ps1 -Backend vulkan
#
# Requires: gh CLI (authenticated) or direct internet access.

param(
    [ValidateSet('all', 'cpu', 'vulkan')]
    [string]$Backend = 'all',
    [string]$Release = 'b13526'
)

$ErrorActionPreference = 'Stop'
$root = Join-Path $env:LOCALAPPDATA 'Ollamax\plugins\engines'
$tmp = Join-Path $env:TEMP 'ollamax-engine-plugins'
New-Item -ItemType Directory -Force -Path $root, $tmp | Out-Null

$backends = if ($Backend -eq 'all') { @('cpu', 'vulkan') } else { @($Backend) }
$assets = @{
    cpu    = "llama-$Release-bin-win-cpu-x64.zip"
    vulkan = "llama-$Release-bin-win-vulkan-x64.zip"
}

foreach ($b in $backends) {
    $asset = $assets[$b]
    $zip = Join-Path $tmp $asset
    $id = [System.IO.Path]::GetFileNameWithoutExtension($asset)
    $dst = Join-Path $root $id

    if (-not (Test-Path $zip)) {
        Write-Host "Downloading $asset ..."
        gh release download $Release --repo ggml-org/llama.cpp --pattern $asset --dir $tmp
    }
    if (-not (Test-Path $zip)) {
        throw "Download failed: $asset"
    }

    if (Test-Path $dst) {
        Remove-Item -Recurse -Force $dst
    }
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    [System.IO.Compression.ZipFile]::ExtractToDirectory($zip, $dst)

    $exe = Get-ChildItem $dst -Recurse -Filter 'llama-server.exe' | Select-Object -First 1
    if (-not $exe) {
        Remove-Item -Recurse -Force $dst
        throw "No llama-server.exe in $asset"
    }
    $relative = $exe.FullName.Substring($dst.Length + 1) -replace '\\', '/'
    $manifest = @{
        id = $id
        name = "llama.cpp $Release $b"
        version = $Release
        backend = $b
        source = "ggml-org/llama.cpp $Release release"
        binary = $relative
    } | ConvertTo-Json -Depth 4
    Set-Content -Path (Join-Path $dst 'manifest.json') -Value $manifest -Encoding UTF8

    Write-Host "Installed $id -> $($exe.FullName)"
}

Write-Host "Done. Plugins are read by Ollamax without a restart."
