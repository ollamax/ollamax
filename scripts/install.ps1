<#
.SYNOPSIS
    Install, upgrade, or uninstall Ollamax on Windows.

.DESCRIPTION
    Downloads and installs Ollamax.

    Quick install:

        irm https://ollamax.com/install.ps1 | iex

    Specific version:

        $env:OLLAMAX_VERSION="0.5.7"; irm https://ollamax.com/install.ps1 | iex

    Preview channel:

        $env:OLLAMAX_CHANNEL="preview"; irm "https://ollamax.com/install.ps1?channel=preview" | iex

    Custom install directory:

        $env:OLLAMAX_INSTALL_DIR="D:\Ollamax"; irm https://ollamax.com/install.ps1 | iex

    Uninstall:

        $env:OLLAMAX_UNINSTALL=1; irm https://ollamax.com/install.ps1 | iex

    Environment variables:

        OLLAMAX_VERSION       Target version (overrides OLLAMAX_CHANNEL)
        OLLAMAX_CHANNEL       Release channel: stable or preview (default: stable)
        OLLAMAX_INSTALL_DIR   Custom install directory (any drive, e.g. D:\Ollama)
        OLLAMAX_MODELS        Custom model storage directory (any drive)
        OLLAMAX_UNINSTALL     Set to 1 to uninstall Ollamax
        OLLAMAX_DEBUG         Enable verbose output

.EXAMPLE
    irm https://ollamax.com/install.ps1 | iex

.EXAMPLE
    $env:OLLAMAX_VERSION = "0.5.7"; irm https://ollamax.com/install.ps1 | iex

.EXAMPLE
    $env:OLLAMAX_CHANNEL = "preview"; irm "https://ollamax.com/install.ps1?channel=preview" | iex

.LINK
    https://ollamax.com
#>

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"

# --------------------------------------------------------------------------
# Configuration from environment variables
# --------------------------------------------------------------------------

$Version      = if ($env:OLLAMAX_VERSION) { $env:OLLAMAX_VERSION } else { "" }
$Channel      = if ($env:OLLAMAX_CHANNEL) { $env:OLLAMAX_CHANNEL } else { "stable" }
$InstallDir   = if ($env:OLLAMAX_INSTALL_DIR) { $env:OLLAMAX_INSTALL_DIR } else { "" }
$ModelsDir    = if ($env:OLLAMAX_MODELS) { $env:OLLAMAX_MODELS } else { "" }
$Uninstall    = $env:OLLAMAX_UNINSTALL -eq "1"
$DebugInstall = [bool]$env:OLLAMAX_DEBUG

# --------------------------------------------------------------------------
# Constants
# --------------------------------------------------------------------------

# OLLAMAX_DOWNLOAD_URL for developer testing only
$DownloadBaseURL = if ($env:OLLAMAX_DOWNLOAD_URL) { $env:OLLAMAX_DOWNLOAD_URL.TrimEnd('/') } else { "https://ollamax.com/download" }
$InnoSetupUninstallGuid = "{44E83376-CE68-45EB-8FC1-393500EB558C}_is1"

# --------------------------------------------------------------------------
# Helpers
# --------------------------------------------------------------------------

function Write-Status {
    param([string]$Message)
    if ($DebugInstall) { Write-Host $Message }
}

function Write-Step {
    param([string]$Message)
    if ($DebugInstall) { Write-Host ">>> $Message" -ForegroundColor Cyan }
}

function Test-Signature {
    param([string]$FilePath)

    $sig = Get-AuthenticodeSignature -FilePath $FilePath
    if ($sig.Status -ne "Valid") {
        Write-Status "  Signature status: $($sig.Status)"
        return $false
    }

    # Verify it's signed by Ollamax Inc. (check exact organization name)
    # Anchor with comma/boundary to prevent "O=Not Ollamax Inc." from matching
    $subject = $sig.SignerCertificate.Subject
    if ($subject -notmatch "(^|, )O=Ollamax Inc\.(,|$)") {
        Write-Status "  Unexpected signer: $subject"
        return $false
    }

    Write-Status "  Signature valid: $subject"
    return $true
}

function Find-InnoSetupInstall {
    # Check both HKCU (per-user) and HKLM (per-machine) locations
    $possibleKeys = @(
        "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\$InnoSetupUninstallGuid",
        "HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\$InnoSetupUninstallGuid",
        "HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\$InnoSetupUninstallGuid"
    )

    foreach ($key in $possibleKeys) {
        if (Test-Path $key) {
            Write-Status "  Found install at: $key"
            return $key
        }
    }
    return $null
}

function Update-SessionPath {
    # Update PATH in current session so 'ollamax' works immediately
    if ($InstallDir) {
        $ollamaxDir = $InstallDir
    } else {
        $ollamaxDir = Join-Path $env:LOCALAPPDATA "Programs\Ollamax"
    }

    # Add to PATH if not already present
    if (Test-Path $ollamaxDir) {
        $currentPath = $env:PATH -split ';'
        if ($ollamaxDir -notin $currentPath) {
            $env:PATH = "$ollamaxDir;$env:PATH"
            Write-Status "  Added $ollamaxDir to session PATH"
        }
    }
}

function Invoke-Download {
    param(
        [string]$Url,
        [string]$OutFile
    )

    Write-Status "  Downloading: $Url"
    try {
        $request = [System.Net.HttpWebRequest]::Create($Url)
        $request.AllowAutoRedirect = $true
        $response = $request.GetResponse()
        $totalBytes = $response.ContentLength
        $stream = $response.GetResponseStream()
        $fileStream = [System.IO.FileStream]::new($OutFile, [System.IO.FileMode]::Create)
        $buffer = [byte[]]::new(65536)
        $totalRead = 0
        $lastUpdate = [DateTime]::MinValue
        $barWidth = 40

        try {
            while (($read = $stream.Read($buffer, 0, $buffer.Length)) -gt 0) {
                $fileStream.Write($buffer, 0, $read)
                $totalRead += $read

                $now = [DateTime]::UtcNow
                if (($now - $lastUpdate).TotalMilliseconds -ge 250) {
                    if ($totalBytes -gt 0) {
                        $pct = [math]::Min(100.0, ($totalRead / $totalBytes) * 100)
                        $filled = [math]::Floor($barWidth * $pct / 100)
                        $empty = $barWidth - $filled
                        $bar = ('#' * $filled) + (' ' * $empty)
                        $pctFmt = $pct.ToString("0.0")
                        Write-Host -NoNewline "`r$bar ${pctFmt}%"
                    } else {
                        $sizeMB = [math]::Round($totalRead / 1MB, 1)
                        Write-Host -NoNewline "`r${sizeMB} MB downloaded..."
                    }
                    $lastUpdate = $now
                }
            }

            # Final progress update
            if ($totalBytes -gt 0) {
                $bar = '#' * $barWidth
                Write-Host "`r$bar 100.0%"
            } else {
                $sizeMB = [math]::Round($totalRead / 1MB, 1)
                Write-Host "`r${sizeMB} MB downloaded.          "
            }
        } finally {
            $fileStream.Close()
            $stream.Close()
            $response.Close()
        }
    } catch {
        if ($_.Exception -is [System.Net.WebException]) {
            $webEx = [System.Net.WebException]$_.Exception
            if ($webEx.Response -and ([System.Net.HttpWebResponse]$webEx.Response).StatusCode -eq [System.Net.HttpStatusCode]::NotFound) {
                throw "Download failed: not found at $Url"
            }
        }
        if ($_.Exception.InnerException -is [System.Net.WebException]) {
            $webEx = [System.Net.WebException]$_.Exception.InnerException
            if ($webEx.Response -and ([System.Net.HttpWebResponse]$webEx.Response).StatusCode -eq [System.Net.HttpStatusCode]::NotFound) {
                throw "Download failed: not found at $Url"
            }
        }
        throw "Download failed for ${Url}: $($_.Exception.Message)"
    }
}

# --------------------------------------------------------------------------
# Uninstall
# --------------------------------------------------------------------------

function Invoke-Uninstall {
    Write-Step "Uninstalling Ollamax"

    $regKey = Find-InnoSetupInstall
    if (-not $regKey) {
        Write-Host ">>> Ollamax is not installed."
        return
    }

    $uninstallString = (Get-ItemProperty -Path $regKey).UninstallString
    if (-not $uninstallString) {
        Write-Warning "No uninstall string found in registry"
        return
    }

    # Strip quotes if present
    $uninstallExe = $uninstallString -replace '"', ''
    Write-Status "  Uninstaller: $uninstallExe"

    if (-not (Test-Path $uninstallExe)) {
        Write-Warning "Uninstaller not found at: $uninstallExe"
        return
    }

    Write-Host ">>> Launching uninstaller..."
    # Run with GUI so user can choose whether to keep models
    Start-Process -FilePath $uninstallExe -Wait

    # Verify removal
    if (Find-InnoSetupInstall) {
        Write-Warning "Uninstall may not have completed"
    } else {
        Write-Host ">>> Ollamax has been uninstalled."
    }
}

# --------------------------------------------------------------------------
# Install
# --------------------------------------------------------------------------

function Invoke-Install {
    # Determine installer URL
    if ($Version) {
        $installerUrl = "$DownloadBaseURL/OllamaxSetup.exe?version=$Version"
    } elseif ($Channel -eq "preview") {
        $installerUrl = "$DownloadBaseURL/OllamaxSetup.exe?channel=preview"
    } elseif ($Channel -ne "stable") {
        throw "Unsupported release channel: $Channel"
    } else {
        $installerUrl = "$DownloadBaseURL/OllamaxSetup.exe"
    }

    # Download installer
    Write-Step "Downloading Ollamax"
    if (-not $DebugInstall) {
        Write-Host ">>> Downloading Ollamax for Windows..."
    }

    $tempInstaller = Join-Path $env:TEMP "OllamaxSetup.exe"
    Invoke-Download -Url $installerUrl -OutFile $tempInstaller

    # Verify signature
    Write-Step "Verifying signature"
    if (-not (Test-Signature -FilePath $tempInstaller)) {
        Remove-Item $tempInstaller -Force -ErrorAction SilentlyContinue
        throw "Installer signature verification failed"
    }

    # Build installer arguments
    $installerArgs = "/VERYSILENT /NORESTART /SUPPRESSMSGBOXES"
    if ($InstallDir) {
        $installerArgs += " /DIR=`"$InstallDir`""
    }
    Write-Status "  Installer args: $installerArgs"

    # Run installer
    Write-Step "Installing Ollamax"
    if (-not $DebugInstall) {
        Write-Host ">>> Installing Ollamax..."
    }

    # Create the model directory and persist OLLAMAX_MODELS before starting the
    # installer, so the app/server launched by the installer sees it immediately.
    if ($ModelsDir) {
        Write-Step "Configuring custom model directory"
        try {
            New-Item -ItemType Directory -Path $ModelsDir -Force | Out-Null
        } catch {
            throw "Unable to create model directory ${ModelsDir}: $($_.Exception.Message)"
        }
        [Environment]::SetEnvironmentVariable("OLLAMAX_MODELS", $ModelsDir, "User")
        $env:OLLAMAX_MODELS = $ModelsDir
        Write-Status "  Models dir: $ModelsDir"
    }

    # Create upgrade marker so the app starts hidden
    # The app checks for this file on startup and removes it after
    $markerDir = Join-Path $env:LOCALAPPDATA "Ollamax"
    $markerFile = Join-Path $markerDir "upgraded"
    if (-not (Test-Path $markerDir)) {
        New-Item -ItemType Directory -Path $markerDir -Force | Out-Null
    }
    New-Item -ItemType File -Path $markerFile -Force | Out-Null
    Write-Status "  Created upgrade marker: $markerFile"

    # Start installer and wait for just the installer process (not children)
    # Using -Wait would wait for Ollamax to exit too, which we don't want
    $proc = Start-Process -FilePath $tempInstaller `
        -ArgumentList $installerArgs `
        -PassThru
    $proc.WaitForExit()

    if ($proc.ExitCode -ne 0) {
        Remove-Item $tempInstaller -Force -ErrorAction SilentlyContinue
        throw "Installation failed with exit code $($proc.ExitCode)"
    }

    # Cleanup
    Remove-Item $tempInstaller -Force -ErrorAction SilentlyContinue

    # Update PATH in current session so 'ollamax' works immediately
    Write-Step "Updating session PATH"
    Update-SessionPath

    Write-Host ">>> Install complete. Run 'ollamax' from the command line."
}

# --------------------------------------------------------------------------
# Main
# --------------------------------------------------------------------------

if ($Uninstall) {
    Invoke-Uninstall
} else {
    Invoke-Install
}
