param(
  [Parameter(Mandatory = $true)][string]$Code,
  [string]$Version = "",
  [string]$Root = ""
)
$ErrorActionPreference = "Stop"

if ($Root -ne "") {
  $root = (Resolve-Path $Root).Path
} else {
  $root = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..\..")).Path
}
$server = Join-Path $root "server"
$webApp = Join-Path $root "web\apps\$Code"
$deploy = Join-Path $server "data\storage\apps\$Code"

if (-not (Test-Path $deploy)) {
  throw "部署目录不存在：$deploy（先执行 csctl plugin new $Code）"
}

Push-Location $server
try {
  Write-Host "[1/3] 编译 csctl"
  go build -o bin\csctl.exe .\cmd\csctl
  if ($LASTEXITCODE -ne 0) { throw "csctl 编译失败" }

  Write-Host "[2/3] 编译插件后端 $Code"
  if ($env:OS -eq "Windows_NT") { $binName = "$Code.exe" } else { $binName = $Code }
  go build -o ".\data\storage\apps\$Code\$binName" ".\cmd\$Code"
  if ($LASTEXITCODE -ne 0) { throw "插件后端编译失败：.\cmd\$Code" }
} finally {
  Pop-Location
}

$hasFrontend = Test-Path (Join-Path $webApp "package.json")
if ($hasFrontend) {
  Write-Host "[3/3] 构建前端 @cs/$Code"
  Push-Location (Join-Path $root "web")
  try {
    pnpm --filter "@cs/$Code" build
    if ($LASTEXITCODE -ne 0) { throw "前端构建失败：@cs/$Code" }
  } finally {
    Pop-Location
  }
  foreach ($f in @("module.mjs", "module.css")) {
    $src = Join-Path (Join-Path $webApp "dist") $f
    if (Test-Path $src) { Copy-Item $src (Join-Path $deploy $f) -Force }
  }
} else {
  Write-Host "[3/3] 无前端，跳过"
}

$manifestPath = Join-Path $deploy "manifest.json"
if (-not (Test-Path $manifestPath)) { throw "缺少 manifest.json：$manifestPath" }

if ($Version -ne "") {
  $json = [System.IO.File]::ReadAllText($manifestPath) | ConvertFrom-Json
  $json.version = $Version
  $text = $json | ConvertTo-Json -Depth 20
  [System.IO.File]::WriteAllText($manifestPath, $text, (New-Object System.Text.UTF8Encoding($false)))
  Write-Host "版本号已更新为 $Version"
}

Write-Host "构建完成：$deploy" -ForegroundColor Green
