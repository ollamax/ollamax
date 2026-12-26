# Build the bundled GGUF conversion runtime that ships inside the Windows
# installer payload (lib\ollamax\converter).
#
# The runtime is a self-contained Python 3.12 (embeddable distribution) with a
# minimal package set: latest unsloth + unsloth_zoo (conversion pipeline lives
# in unsloth_zoo.llama_cpp), CPU torch and the llama.cpp converter deps. It lets
# users convert models to GGUF without installing Python or Unsloth themselves.
#
# Usage:
#   powershell -ExecutionPolicy Bypass -File scripts\build_converter_runtime.ps1
#   powershell -ExecutionPolicy Bypass -File scripts\build_converter_runtime.ps1 -TargetDir D:\dist\lib\ollamax\converter
#
# Mirrors are configurable for mainland China networks:
#   -PythonIndex  https://registry.npmmirror.com/-/binary/python/
#   -PipIndex     https://mirrors.aliyun.com/pypi/simple/

param(
    [string]$TargetDir = (Join-Path $PSScriptRoot '..\dist\windows-amd64\lib\ollamax\converter'),
    [string]$PythonVersion = '3.12.10',
    [string]$TorchVersion = '2.9.1',
    [string]$PythonIndex = 'https://registry.npmmirror.com/-/binary/python/',
    [string]$PipIndex = 'https://mirrors.aliyun.com/pypi/simple/'
)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.IO.Compression.FileSystem

$pyShort = ($PythonVersion -split '\.')[0..1] -join ''
$pyDir = Join-Path $TargetDir 'python'
$siteDir = Join-Path $TargetDir 'Lib\site-packages'
New-Item -ItemType Directory -Force -Path $pyDir, $siteDir | Out-Null

# 1. Embeddable Python runtime.
$pythonExe = Join-Path $pyDir 'python.exe'
if (-not (Test-Path $pythonExe)) {
    $zipName = "python-$PythonVersion-embed-amd64.zip"
    $zipPath = Join-Path $env:TEMP $zipName
    if (-not (Test-Path $zipPath)) {
        $url = "$PythonIndex$PythonVersion/$zipName"
        Write-Output "Downloading $url"
        Invoke-WebRequest -Uri $url -OutFile $zipPath -UseBasicParsing
    }
    Write-Output "Extracting $zipName -> $pyDir"
    [System.IO.Compression.ZipFile]::ExtractToDirectory($zipPath, $pyDir)
}

# 2. Point the embeddable runtime at converter\Lib\site-packages and run site.
$pthContent = "python$pyShort.zip`n.`n..\Lib\site-packages`n`nimport site`n"
Set-Content -Path (Join-Path $pyDir "python$pyShort._pth") -Value $pthContent -Encoding ASCII -NoNewline

# 3. Install packages for the target interpreter (cross-version target install
#    so building does not require Python $PythonVersion on the build machine).
$common = @(
    'install', '--target', $siteDir, '--index-url', $PipIndex,
    '--only-binary=:all:', '--python-version', '3.12', '--platform', 'win_amd64',
    '--implementation', 'cp', '--abi', 'cp312',
    '--no-warn-script-location', '--quiet', '--upgrade'
)
$deps = @(
    "torch==$TorchVersion", 'transformers', 'tokenizers', 'safetensors', 'numpy',
    'sentencepiece', 'protobuf', 'gguf', 'psutil', 'requests', 'tqdm', 'pyyaml',
    'packaging', 'filelock', 'regex', 'huggingface_hub', 'sympy', 'networkx',
    'jinja2', 'fsspec', 'typing_extensions', 'mpmath', 'markupsafe', 'colorama',
    'charset_normalizer', 'idna', 'certifi', 'urllib3', 'typer', 'click', 'rich',
    'structlog', 'tyro', 'nest-asyncio', 'pydantic', 'wheel'
)
Write-Output 'Installing conversion runtime dependencies...'
& python -m pip @common @deps
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

# 4. Latest Unsloth packages (pure Python; heavy training extras intentionally
#    skipped because the converter only uses unsloth_zoo.llama_cpp).
Write-Output 'Installing unsloth + unsloth_zoo...'
& python -m pip @common --no-deps unsloth unsloth_zoo
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

# 5. Sanity check: the bundled interpreter can import the conversion pipeline.
$env:UNSLOTH_IS_PRESENT = '1'
& $pythonExe -c "import unsloth_zoo.llama_cpp as m; import torch, transformers; print('converter runtime ok:', torch.__version__, transformers.__version__)"
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
Remove-Item Env:UNSLOTH_IS_PRESENT -ErrorAction SilentlyContinue

$unslothVer = (Get-ChildItem $siteDir -Directory -Filter 'unsloth-*.dist-info' | Select-Object -First 1).Name
Write-Output "Converter runtime ready at $TargetDir ($unslothVer)"
