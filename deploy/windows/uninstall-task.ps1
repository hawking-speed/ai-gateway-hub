<#
.SYNOPSIS
    Stops and unregisters the SmartAIRouter Scheduled Task.
.EXAMPLE
    powershell -ExecutionPolicy Bypass -File .\uninstall-task.ps1
#>
param(
    [string]$TaskName = "SmartAIRouter"
)

$ErrorActionPreference = "SilentlyContinue"

$task = Get-ScheduledTask -TaskName $TaskName
if ($null -ne $task) {
    Stop-ScheduledTask -TaskName $TaskName
    Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false
    Write-Host "Scheduled task '$TaskName' removed."
} else {
    Write-Host "Scheduled task '$TaskName' not found."
}

Get-Process -Name "smart-ai-router" | Stop-Process -Force
