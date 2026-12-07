﻿param(
  [string]$Root = "",
  [int]$BackendPort = 8080,
  [int]$PlatformPort = 5174,
  [int]$AdminPort = 5173,
  [int]$SitePort = 5175,
  [switch]$SkipFrontend,
  [switch]$ForceSeed
)
$ErrorActionPreference = "Stop"

if ($Root -ne "") {
  $root = (Resolve-Path $Root).Path
} else {
  $root = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..\..")).Path
}
$server = Join-Path $root "server"
$web = Join-Path $root "web"
$runDir = Join-Path $root ".run"

if (-not (Test-Path (Join-Path $server "go.mod"))) {
  throw "Root 不是有效的 chongsheng-aigc 框架目录：$root"
}
New-Item -ItemType Directory -Force -Path $runDir | Out-Null

function Test-Port([int]$Port) {
  $client = New-Object System.Net.Sockets.TcpClient
  try {
    $iar = $client.BeginConnect("127.0.0.1", $Port, $null, $null)
    if (-not $iar.AsyncWaitHandle.WaitOne(300)) { return $false }
    $client.EndConnect($iar)
    return $true
  } catch {
    return $false
  } finally {
    $client.Close()
  }
}

function Wait-Port([int]$Port, [int]$TimeoutSec) {
  $deadline = (Get-Date).AddSeconds($TimeoutSec)
  while ((Get-Date) -lt $deadline) {
    if (Test-Port $Port) { return $true }
    Start-Sleep -Seconds 1
  }
  return $false
}

function Test-Health([int]$Port) {
  try {
    $res = Invoke-WebRequest -Uri "http://127.0.0.1:$Port/api/healthz" -UseBasicParsing -TimeoutSec 3
    return $res.StatusCode -eq 200
  } catch {
    return $false
  }
}

function Start-Logged([string]$Name, [string]$File, [string]$WorkDir, [string[]]$Arguments) {
  $out = Join-Path $runDir "$Name.log"
  $err = Join-Path $runDir "$Name.err.log"
  $proc = Start-Process -FilePath $File -ArgumentList $Arguments -WorkingDirectory $WorkDir `
    -WindowStyle Hidden -RedirectStandardOutput $out -RedirectStandardError $err -PassThru
  Set-Content -Path (Join-Path $runDir "$Name.pid") -Value $proc.Id -Encoding ASCII
  return $proc
}

# ---- 依赖 ----
Write-Host "[1/4] 检查工具链"
if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw "未找到 go，请先安装 Go 1.23+" }
if (-not $SkipFrontend -and -not (Get-Command pnpm -ErrorAction SilentlyContinue)) {
  throw "未找到 pnpm，请先安装 Node.js 20+ 与 pnpm 9+"
}

Write-Host "[2/4] 安装依赖（已缓存时很快）"
Push-Location $server
try {
  go mod download
  if ($LASTEXITCODE -ne 0) { throw "go mod download 失败" }
  go build -o bin\csctl.exe .\cmd\csctl
  if ($LASTEXITCODE -ne 0) { throw "csctl 构建失败" }
} finally {
  Pop-Location
}

if (-not $SkipFrontend -and -not (Test-Path (Join-Path $web "node_modules"))) {
  Push-Location $web
  try {
    pnpm install
    if ($LASTEXITCODE -ne 0) { throw "pnpm install 失败" }
  } finally {
    Pop-Location
  }
}

# ---- 数据库 ----
Write-Host "[3/4] 初始化数据库"
$dbFile = Join-Path $server "data\chongsheng.db"
$freshDb = -not (Test-Path $dbFile)
Push-Location $server
try {
  .\bin\csctl.exe migrate --all
  if ($LASTEXITCODE -ne 0) { throw "数据库迁移失败" }
  if ($ForceSeed -or ($freshDb -and $env:CS_ENV -ne "prod")) {
    .\bin\csctl.exe seed --demo
    if ($LASTEXITCODE -ne 0) { throw "演示数据初始化失败" }
  } else {
    Write-Host "  数据库已存在，跳过演示数据（需要时加 -ForceSeed）"
  }
} finally {
  Pop-Location
}

# ---- 后端 ----
Write-Host "[4/4] 启动后端与前端"
if (Test-Port $BackendPort) {
  if (-not (Test-Health $BackendPort)) {
    throw "端口 $BackendPort 已被占用，但 /api/healthz 不可用。请先释放该端口。"
  }
  Write-Host "  后端已在 $BackendPort 端口运行，复用现有进程。"
} else {
  Push-Location $server
  try {
    go build -o bin\server.exe .\cmd\server
    if ($LASTEXITCODE -ne 0) { throw "后端构建失败" }
  } finally {
    Pop-Location
  }
  $prevAddr = $env:CS_HTTP_ADDR
  $env:CS_HTTP_ADDR = ":$BackendPort"
  try {
    Start-Logged "server" (Join-Path $server "bin\server.exe") $server @() | Out-Null
  } finally {
    if ($null -eq $prevAddr) { Remove-Item Env:CS_HTTP_ADDR -ErrorAction SilentlyContinue } else { $env:CS_HTTP_ADDR = $prevAddr }
  }
  if (-not (Wait-Port $BackendPort 60)) {
    throw "后端启动超时，查看日志：$runDir\server.err.log"
  }
  $healthy = $false
  for ($i = 0; $i -lt 30; $i++) {
    if (Test-Health $BackendPort) { $healthy = $true; break }
    Start-Sleep -Seconds 1
  }
  if (-not $healthy) {
    throw "后端健康检查失败，查看日志：$runDir\server.err.log"
  }
  Write-Host "  后端已启动：http://127.0.0.1:$BackendPort/api"
}

# ---- 前端 ----
if (-not $SkipFrontend) {
  $pnpm = (Get-Command pnpm -ErrorAction SilentlyContinue).Source
  if (-not $pnpm) { $pnpm = "pnpm" }

  $frontends = @(
    @{ Name = "platform"; Port = $PlatformPort; Filter = "@cs/platform" },
    @{ Name = "admin"; Port = $AdminPort; Filter = "@cs/admin" },
    @{ Name = "site"; Port = $SitePort; Filter = "@cs/site" }
  )
  $prevTarget = $env:VITE_PROXY_TARGET
  $env:VITE_PROXY_TARGET = "http://127.0.0.1:$BackendPort"
  try {
    foreach ($fe in $frontends) {
      if (Test-Port $fe.Port) {
        Write-Host "  $($fe.Name) 已在 $($fe.Port) 端口运行，复用现有进程。"
        continue
      }
      Start-Logged $fe.Name $pnpm $web @("--filter", $fe.Filter, "dev") | Out-Null
      if (Wait-Port $fe.Port 90) {
        Write-Host "  $($fe.Name) 已启动：http://localhost:$($fe.Port)"
      } else {
        Write-Host "  警告：$($fe.Name) 未在 90 秒内就绪，查看日志：$runDir\$($fe.Name).err.log" -ForegroundColor Yellow
      }
    }
  } finally {
    if ($null -eq $prevTarget) { Remove-Item Env:VITE_PROXY_TARGET -ErrorAction SilentlyContinue } else { $env:VITE_PROXY_TARGET = $prevTarget }
  }
}

# ---- 汇总 ----
Write-Host ""
Write-Host "服务已就绪" -ForegroundColor Green
Write-Host "  后端 API   http://127.0.0.1:$BackendPort/api"
if (-not $SkipFrontend) {
  Write-Host "  总后台     http://localhost:$PlatformPort   （admin / Admin@123456）"
  Write-Host "  租户后台   http://localhost:$AdminPort   （13800000000 / Admin@123456）"
  Write-Host "  站点       http://localhost:$SitePort"
}
Write-Host "  日志目录   $runDir"
Write-Host "  停止服务   powershell -ExecutionPolicy Bypass -File `"$PSScriptRoot\stop.ps1`" -Root `"$root`""
