<#
.SYNOPSIS
    Registers and starts a hidden AtLogOn Scheduled Task for smart-ai-router.exe.
.EXAMPLE
    powershell -ExecutionPolicy Bypass -File .\install-task.ps1
    powershell -ExecutionPolicy Bypass -File .\install-task.ps1 -InstallDir "C:\ai-gateway-hub"
#>
param(
    [string]$InstallDir = (Join-Path $env:LOCALAPPDATA "ai-gateway-hub"),
    [string]$TaskName = "SmartAIRouter"
)

$ErrorActionPreference = "Stop"

$ExePath = Join-Path $InstallDir "smart-ai-router.exe"
$ConfigPath = Join-Path $InstallDir "config.yaml"

if (-not (Test-Path $ExePath)) {
    throw "smart-ai-router.exe not found at: $ExePath"
}

if (-not (Test-Path $ConfigPath)) {
    throw "config.yaml not found at: $ConfigPath (copy smart-ai-router config.example.yaml first)"
}

# Run hidden via PowerShell so no console window flashes at logon
$RunnerCommand = "`$env:ROUTER_CONFIG='$ConfigPath'; Set-Location '$InstallDir'; & '$ExePath'"
$Action = New-ScheduledTaskAction `
    -Execute "powershell.exe" `
    -Argument "-NoProfile -NonInteractive -WindowStyle Hidden -Command `"$RunnerCommand`"" `
    -WorkingDirectory $InstallDir

$Trigger = New-ScheduledTaskTrigger -AtLogOn -User $env:USERNAME

$Settings = New-ScheduledTaskSettingsSet `
    -AllowStartIfOnBatteries `
    -DontStopIfGoingOnBatteries `
    -ExecutionTimeLimit (New-TimeSpan -Seconds 0) `
    -RestartCount 3 `
    -RestartInterval (New-TimeSpan -Minutes 1) `
    -MultipleInstances IgnoreNew

$Principal = New-ScheduledTaskPrincipal `
    -UserId $env:USERNAME `
    -LogonType Interactive `
    -RunLevel Limited

Register-ScheduledTask `
    -TaskName $TaskName `
    -Action $Action `
    -Trigger $Trigger `
    -Settings $Settings `
    -Principal $Principal `
    -Description "AI Gateway Hub - Cross-Network LAN/WAN Smart Router" `
    -Force | Out-Null

Start-ScheduledTask -TaskName $TaskName
Write-Host "Scheduled task '$TaskName' registered and started."
