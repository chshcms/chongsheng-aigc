param(
  [string]$Root = "",
  [string]$RepoUrl = "",
  [string]$TargetDir = ""
)
$ErrorActionPreference = "Stop"

# 默认官方仓库；用户可用 -RepoUrl 或 CHONGSHENG_REPO_URL 覆盖
$DefaultRepoUrl = "https://gitee.com/chshcms/chongsheng-aigc.git"

function Test-FrameworkRoot([string]$Path) {
  if ([string]::IsNullOrWhiteSpace($Path)) { return $false }
  if (-not (Test-Path $Path)) { return $false }
  $markers = @(
    "server\go.mod",
    "server\internal\plugin\sdk\runtime.go",
    "server\cmd\csctl",
    "web\packages\plugin-contract"
  )
  foreach ($m in $markers) {
    if (-not (Test-Path (Join-Path $Path $m))) { return $false }
  }
  return $true
}

function Write-FrameworkRoot([string]$Path) {
  Write-Output (Resolve-Path $Path).Path
}

# 1. 显式传入的 Root
if ($Root -ne "") {
  if (Test-FrameworkRoot $Root) { Write-FrameworkRoot $Root; exit 0 }
  throw "指定的 Root 不是有效的 chongsheng-aigc 框架目录：$Root"
}

# 2. 技能所在仓库（项目内安装）
$derived = Join-Path $PSScriptRoot "..\..\..\.."
if (Test-FrameworkRoot $derived) { Write-FrameworkRoot $derived; exit 0 }

# 3. 当前工作目录
$cwd = (Get-Location).Path
if (Test-FrameworkRoot $cwd) { Write-FrameworkRoot $cwd; exit 0 }

# 4. 未安装，执行安装
if ([string]::IsNullOrWhiteSpace($RepoUrl)) { $RepoUrl = $env:CHONGSHENG_REPO_URL }
if ([string]::IsNullOrWhiteSpace($RepoUrl)) { $RepoUrl = $DefaultRepoUrl }
if (-not (Get-Command git -ErrorAction SilentlyContinue)) {
  throw "未找到 git，无法克隆框架仓库。请先安装 git。"
}

if ($TargetDir -eq "") { $TargetDir = Join-Path $cwd "chongsheng-aigc" }
if (Test-Path $TargetDir) {
  $items = Get-ChildItem -Force $TargetDir -ErrorAction SilentlyContinue
  if ($items) {
    throw "目标目录已存在且非空：$TargetDir。请换一个 -TargetDir，或清理后重试。"
  }
}

Write-Host "正在克隆框架：$RepoUrl -> $TargetDir"
git clone --depth 1 $RepoUrl $TargetDir
if ($LASTEXITCODE -ne 0) {
  throw "git clone 失败（退出码 $LASTEXITCODE）。请检查仓库地址、网络与访问权限。"
}

if (-not (Test-FrameworkRoot $TargetDir)) {
  throw "克隆完成，但目录结构不符合 chongsheng-aigc 框架：$TargetDir"
}

Write-FrameworkRoot $TargetDir
