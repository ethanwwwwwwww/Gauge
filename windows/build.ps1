$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot
New-Item -ItemType Directory -Force -Path dist | Out-Null
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"
go build -trimpath -ldflags="-H=windowsgui -s -w" -o dist\Gauge.exe .\cmd\gauge
Write-Host "Built: $PSScriptRoot\dist\Gauge.exe"
Get-Item dist\Gauge.exe | Select-Object Name, Length, LastWriteTime
