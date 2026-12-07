# 崇胜 AIGC 数据恢复脚本（Windows PowerShell 5+）。
# 从 backup.ps1 生成的 zip 恢复 server/data（当前数据库先另存为 .bak-yyyyMMdd-HHmmss）。
# 用法：
#   powershell -ExecutionPolicy Bypass -File deploy/scripts/restore.ps1 -Archive backups/backup-20260101-120000.zip
#   powershell -ExecutionPolicy Bypass -File deploy/scripts/restore.ps1 -Archive <zip> -Force
# 恢复前必须停止后端进程，避免 SQLite 文件被占用或写入脏数据。

[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$Archive,
    [string]$Root,
    [switch]$Force
)

$ErrorActionPreference = 'Stop'

if (-not $Root) {
    $Root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
}
if (-not (Test-Path -LiteralPath $Root -PathType Container)) {
    Write-Host "恢复失败：仓库根目录不存在：$Root" -ForegroundColor Red
    exit 1
}
$Root = (Resolve-Path -LiteralPath $Root).Path

if (-not (Test-Path -LiteralPath $Archive -PathType Leaf)) {
    Write-Host "恢复失败：备份文件不存在：$Archive" -ForegroundColor Red
    exit 1
}
$Archive = (Resolve-Path -LiteralPath $Archive).Path

$dataDir = Join-Path $Root 'server/data'
$dbFile = Join-Path $dataDir 'chongsheng.db'

if (-not $Force) {
    if (-not [Environment]::UserInteractive) {
        Write-Host '恢复失败：非交互环境必须显式指定 -Force。' -ForegroundColor Red
        exit 2
    }
    Write-Host "即将用以下备份覆盖 $dataDir：" -ForegroundColor Yellow
    Write-Host "  $Archive"
    $answer = Read-Host '请输入 yes 继续（其他任意输入取消）'
    if ($answer -notin @('yes', 'y')) {
        Write-Host '已取消恢复。'
        exit 2
    }
}

$staging = Join-Path ([System.IO.Path]::GetTempPath()) ("cs-restore-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $staging -Force | Out-Null

try {
    Expand-Archive -LiteralPath $Archive -DestinationPath $staging -Force

    # 兼容两种归档布局：直接包含 chongsheng.db，或包含 server/data 目录层级。
    $sourceDir = $null
    if (Test-Path -LiteralPath (Join-Path $staging 'server/data/chongsheng.db') -PathType Leaf) {
        $sourceDir = Join-Path $staging 'server/data'
    } elseif (Test-Path -LiteralPath (Join-Path $staging 'chongsheng.db') -PathType Leaf) {
        $sourceDir = $staging
    } else {
        $found = Get-ChildItem -LiteralPath $staging -Recurse -Filter 'chongsheng.db' -File | Select-Object -First 1
        if ($found) {
            $sourceDir = $found.DirectoryName
        }
    }
    if (-not $sourceDir) {
        Write-Host '恢复失败：备份包中未找到 chongsheng.db。' -ForegroundColor Red
        exit 1
    }

    New-Item -ItemType Directory -Path $dataDir -Force | Out-Null

    $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
    if (Test-Path -LiteralPath $dbFile -PathType Leaf) {
        $backupFile = "$dbFile.bak-$stamp"
        Copy-Item -LiteralPath $dbFile -Destination $backupFile -Force
        Write-Host "当前数据库已另存：$backupFile" -ForegroundColor Yellow
    }

    Copy-Item -LiteralPath (Join-Path $sourceDir 'chongsheng.db') -Destination $dbFile -Force
    foreach ($suffix in @('-wal', '-shm')) {
        $sourceSidecar = Join-Path $sourceDir "chongsheng.db$suffix"
        $targetSidecar = "$dbFile$suffix"
        if (Test-Path -LiteralPath $sourceSidecar -PathType Leaf) {
            Copy-Item -LiteralPath $sourceSidecar -Destination $targetSidecar -Force
        } elseif (Test-Path -LiteralPath $targetSidecar -PathType Leaf) {
            Remove-Item -LiteralPath $targetSidecar -Force
        }
    }

    $sourceStorage = Join-Path $sourceDir 'storage'
    if (Test-Path -LiteralPath $sourceStorage -PathType Container) {
        $targetStorage = Join-Path $dataDir 'storage'
        if (Test-Path -LiteralPath $targetStorage) {
            Remove-Item -LiteralPath $targetStorage -Recurse -Force
        }
        Copy-Item -LiteralPath $sourceStorage -Destination $targetStorage -Recurse -Force
    } else {
        Write-Host '提示：备份包中不含 storage 目录，已跳过媒体文件恢复。' -ForegroundColor Yellow
    }

    Write-Host '恢复完成。请启动后端并验证健康检查与关键页面。' -ForegroundColor Green
    Write-Host "  数据目录：$dataDir"
} catch {
    Write-Host "恢复失败：$($_.Exception.Message)" -ForegroundColor Red
    exit 1
} finally {
    if (Test-Path -LiteralPath $staging) {
        Remove-Item -LiteralPath $staging -Recurse -Force -ErrorAction SilentlyContinue
    }
}
