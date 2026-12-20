# Hot-update inference engine plugins without rebuilding Ollamax.
#
# Stable IDs keep model bindings valid across updates. Files are swapped in
# place, and Ollamax re-probes a plugin automatically when its executable
# changes, so no restart is required.
#
# Examples:
#   powershell -ExecutionPolicy Bypass -File scripts\update-engine-plugins.ps1
#   powershell -ExecutionPolicy Bypass -File scripts\update-engine-plugins.ps1 -Engine llama-vulkan
#   powershell -ExecutionPolicy Bypass -File scripts\update-engine-plugins.ps1 -Engine ik-llama-cpu -Rebuild
#   powershell -ExecutionPolicy Bypass -File scripts\update-engine-plugins.ps1 -Check

param(
    [ValidateSet('all', 'llama-cpu', 'llama-vulkan', 'ik-llama-cpu')]
    [string]$Engine = 'all',
    [switch]$Check,
    [switch]$Rebuild,
    [string]$IkSource = ''
)

$ErrorActionPreference = 'Stop'
$root = Join-Path $env:LOCALAPPDATA 'Ollamax\plugins\engines'
$tmp = Join-Path $env:TEMP 'ollamax-engine-update'
New-Item -ItemType Directory -Force -Path $root, $tmp | Out-Null

function Get-Manifest([string]$dir) {
    $path = Join-Path $dir 'manifest.json'
    if (Test-Path $path) { return Get-Content $path -Raw | ConvertFrom-Json }
    return $null
}

function Write-Manifest([string]$dir, [hashtable]$fields) {
    $manifest = $fields | ConvertTo-Json -Depth 4
    Set-Content -Path (Join-Path $dir 'manifest.json') -Value $manifest -Encoding UTF8
}

function Install-Directory([string]$staging, [string]$target, [hashtable]$manifestFields) {
    $exe = Get-ChildItem $staging -Recurse -Filter 'llama-server.exe' | Select-Object -First 1
    if (-not $exe) { throw "staging directory has no llama-server.exe: $staging" }
    $relative = $exe.FullName.Substring($staging.Length + 1) -replace '\\', '/'
    $manifestFields['binary'] = $relative
    $manifestFields['updated_at'] = (Get-Date).ToUniversalTime().ToString('o')
    Write-Manifest $staging $manifestFields

    $old = "$target.old"
    if (Test-Path $old) { Remove-Item -Recurse -Force $old }
    if (Test-Path $target) { Rename-Item $target $old }
    try {
        Rename-Item $staging $target
        if (Test-Path $old) { Remove-Item -Recurse -Force $old }
    } catch {
        if ((Test-Path $old) -and -not (Test-Path $target)) { Rename-Item $old $target }
        throw
    }
    Write-Host "Updated $target -> $($manifestFields['release'])"
}

function Update-Llama([string]$id, [string]$backend, [string]$name) {
    $tag = (gh api repos/ggml-org/llama.cpp/releases/latest --jq '.tag_name').Trim()
    $target = Join-Path $root $id
    $current = Get-Manifest $target
    if ($Check) {
        Write-Host "$id : installed=$($current.release) latest=$tag"
        return
    }
    if ($current -and $current.release -eq $tag -and -not $Rebuild) {
        Write-Host "$id already at $tag (use -Rebuild to force)"
        return
    }

    $asset = "llama-$tag-bin-win-$backend-x64.zip"
    $zip = Join-Path $tmp $asset
    if (-not (Test-Path $zip) -or $Rebuild) {
        gh release download $tag --repo ggml-org/llama.cpp --pattern $asset --dir $tmp
    }
    $staging = Join-Path $tmp "$id-staging"
    if (Test-Path $staging) { Remove-Item -Recurse -Force $staging }
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    [System.IO.Compression.ZipFile]::ExtractToDirectory($zip, $staging)
    Install-Directory $staging $target @{
        id = $id; name = $name; version = $tag; release = $tag
        backend = $backend; source = 'ggml-org/llama.cpp'
    }
}

function Update-Ik([string]$id) {
    $target = Join-Path $root $id
    $current = Get-Manifest $target
    $src = if ($IkSource) { $IkSource } else { Join-Path $env:TEMP 'opencode\ik_llama.cpp-src' }

    if ($Check) {
        Write-Host "$id : installed=$($current.release) source=$src"
        return
    }
    if ((Test-Path $target) -and -not $Rebuild) {
        Write-Host "$id already installed (use -Rebuild to pull and rebuild)"
        return
    }
    if (-not (Test-Path (Join-Path $src 'CMakeLists.txt'))) {
        throw "ik_llama.cpp source not found at $src (clone it or pass -IkSource)"
    }

    if (Test-Path (Join-Path $src '.git')) {
        git -C $src fetch --all --depth=1
        git -C $src reset --hard origin/main
    }
    $commit = 'local'
    if (Test-Path (Join-Path $src '.git')) {
        $commit = (git -C $src rev-parse --short HEAD).Trim()
    }

    $build = Join-Path $src 'build'
    Push-Location $src
    try {
        $env:PATH = 'C:\msys64\ucrt64\bin;' + $env:PATH
        cmake -B build -DCMAKE_BUILD_TYPE=Release -DGGML_NATIVE=ON -DGGML_LLAMAFILE=OFF
        cmake --build build --config Release -j 8 --target llama-server
    } finally {
        Pop-Location
    }

    $staging = Join-Path $tmp "$id-staging"
    if (Test-Path $staging) { Remove-Item -Recurse -Force $staging }
    New-Item -ItemType Directory -Force $staging | Out-Null
    $exe = Get-ChildItem $build -Recurse -Filter 'llama-server.exe' | Select-Object -First 1
    if (-not $exe) { throw 'ik_llama.cpp build produced no llama-server.exe' }
    Copy-Item $exe.FullName $staging -Force
    # Copy runtime DLLs that sit beside the executable in the build tree.
    Get-ChildItem $exe.Directory -Filter '*.dll' | ForEach-Object { Copy-Item $_.FullName $staging -Force }

    Install-Directory $staging $target @{
        id = $id; name = 'ik_llama.cpp (SOTA quants)'; version = $commit
        release = $commit; backend = 'cpu'; source = 'ikawrakow/ik_llama.cpp'
    }
}

switch ($Engine) {
    'all' { Update-Llama 'llama-cpu' 'cpu' 'llama.cpp CPU'; Update-Llama 'llama-vulkan' 'vulkan' 'llama.cpp Vulkan'; Update-Ik 'ik-llama-cpu' }
    'llama-cpu' { Update-Llama 'llama-cpu' 'cpu' 'llama.cpp CPU' }
    'llama-vulkan' { Update-Llama 'llama-vulkan' 'vulkan' 'llama.cpp Vulkan' }
    'ik-llama-cpu' { Update-Ik 'ik-llama-cpu' }
}
