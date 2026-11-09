# Install the Demo Studio launcher with the branded Windows icon.
# This script does not touch CS:GO, installed REC presets, or user settings.
param(
    [switch]$NoDesktop,
    [switch]$NoStartMenu
)

$ErrorActionPreference = 'Stop'
$projectDir = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$exe = Join-Path $projectDir 'DemoManager.exe'
$icon = Join-Path $projectDir 'cmd\demo-manager-gui\resources\demo-studio.ico'
if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) {
    throw "DemoManager.exe was not found at $exe"
}
if (-not (Test-Path -LiteralPath $icon -PathType Leaf)) {
    throw "Demo Studio icon was not found at $icon"
}

$shell = New-Object -ComObject WScript.Shell
$backupRoot = Join-Path $projectDir '.tools\local-backups\shortcuts'
$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'

function Set-DemoShortcut {
    param([string]$Path)

    $dir = Split-Path -Path $Path -Parent
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    if (Test-Path -LiteralPath $Path) {
        $existing = $shell.CreateShortcut($Path)
        # Never rewrite a shortcut to someone else's similarly named app.
        if ($existing.TargetPath -and
            -not [string]::Equals([IO.Path]::GetFullPath($existing.TargetPath),
                [IO.Path]::GetFullPath($exe), [StringComparison]::OrdinalIgnoreCase)) {
            throw "Refusing to replace unrelated shortcut: $Path"
        }
        New-Item -ItemType Directory -Force -Path $backupRoot | Out-Null
        $backup = Join-Path $backupRoot ("{0}-{1}.lnk" -f [IO.Path]::GetFileNameWithoutExtension($Path), $stamp)
        Copy-Item -LiteralPath $Path -Destination $backup -ErrorAction Stop
        Write-Host "Shortcut backup: $backup"
    }

    $shortcut = $shell.CreateShortcut($Path)
    $shortcut.TargetPath = $exe
    $shortcut.WorkingDirectory = $projectDir
    $shortcut.Arguments = ''
    $shortcut.IconLocation = "$icon,0"
    $shortcut.Description = 'Demo Studio - CS:GO replay and voice manager'
    $shortcut.WindowStyle = 1
    $shortcut.Save()

    $verified = $shell.CreateShortcut($Path)
    if (-not [string]::Equals($verified.TargetPath, $exe, [StringComparison]::OrdinalIgnoreCase) -or
        $verified.IconLocation -notlike "$icon*") {
        throw "Shortcut verification failed: $Path"
    }
    Write-Host "Shortcut ready: $Path"
}

if (-not $NoDesktop) {
    Set-DemoShortcut (Join-Path ([Environment]::GetFolderPath('Desktop')) 'Demo Studio.lnk')
}
if (-not $NoStartMenu) {
    # Keep the existing DemoManager shortcut name so the Start menu does not
    # leave an obsolete launcher that points at a different executable.
    Set-DemoShortcut (Join-Path ([Environment]::GetFolderPath('Programs')) 'DemoManager.lnk')
}
