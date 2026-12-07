param(
  [Parameter(Mandatory = $true)][string]$Code,
  [string]$Root = ""
)
$ErrorActionPreference = "Stop"

if ($Root -ne "") {
  $root = (Resolve-Path $Root).Path
} else {
  $root = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..\..")).Path
}
$deploy = Join-Path $root "server\data\storage\apps\$Code"
$manifestPath = Join-Path $deploy "manifest.json"

if (-not (Test-Path $manifestPath)) {
  throw "缺少 manifest.json：$manifestPath"
}

$manifest = [System.IO.File]::ReadAllText($manifestPath) | ConvertFrom-Json
$version = "1.0.0"
if ($manifest.version) { $version = $manifest.version }

$outDir = Join-Path $root "dist"
if (-not (Test-Path $outDir)) {
  New-Item -ItemType Directory -Path $outDir | Out-Null
}

$zip = Join-Path $outDir "$Code-$version.zip"
if (Test-Path $zip) { Remove-Item $zip -Force }

Compress-Archive -Path (Join-Path $deploy "*") -DestinationPath $zip -Force
$size = [math]::Round((Get-Item $zip).Length / 1KB, 1)

Write-Host "打包完成：$zip（$size KB）" -ForegroundColor Green
