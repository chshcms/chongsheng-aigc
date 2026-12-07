# 崇胜 AIGC 数据备份脚本（Windows PowerShell 5+）。
# 备份 server/data/chongsheng.db（含 -wal/-shm）与 server/data/storage 到 backups/backup-yyyyMMdd-HHmmss.zip。
# 用法：
#   powershell -ExecutionPolicy Bypass -File deploy/scripts/backup.ps1
#   powershell -ExecutionPolicy Bypass -File deploy/scripts/backup.ps1 -Root D:\chongsheng-aigc
# 建议先停止后端，避免 SQLite 在线写入导致备份不一致。

[CmdletBinding()]
param(
    [string]$Root
)

$ErrorActionPreference = 'Stop'

if (-not $Root) {
    $Root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
}
if (-not (Test-Path -LiteralPath $Root -PathType Container)) {
    Write-Host "备份失败：仓库根目录不存在：$Root" -ForegroundColor Red
    exit 1
}
$Root = (Resolve-Path -LiteralPath $Root).Path

$dataDir = Join-Path $Root 'server/data'
$dbFile = Join-Path $dataDir 'chongsheng.db'
$storageDir = Join-Path $dataDir 'storage'

$missing = @()
if (-not (Test-Path -LiteralPath $dbFile -PathType Leaf)) {
    $missing += $dbFile
}
if (-not (Test-Path -LiteralPath $storageDir -PathType Container)) {
    $missing += $storageDir
}
if ($missing.Count -gt 0) {
    Write-Host '备份失败：以下数据路径不存在，未生成备份包。' -ForegroundColor Red
    $missing | ForEach-Object { Write-Host "  - $_" }
    Write-Host '请先启动服务生成数据，或检查 -Root 参数是否指向正确的仓库根目录。' -ForegroundColor Yellow
    exit 1
}

$backupDir = Join-Path $Root 'backups'
New-Item -ItemType Directory -Path $backupDir -Force | Out-Null

$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$archive = Join-Path $backupDir "backup-$stamp.zip"
$staging = Join-Path ([System.IO.Path]::GetTempPath()) ("cs-backup-" + [Guid]::NewGuid().ToString('N'))

New-Item -ItemType Directory -Path $staging -Force | Out-Null
try {
    Copy-Item -LiteralPath $dbFile -Destination (Join-Path $staging 'chongsheng.db') -Force
    foreach ($suffix in @('-wal', '-shm')) {
        $sidecar = "$dbFile$suffix"
        if (Test-Path -LiteralPath $sidecar -PathType Leaf) {
            Copy-Item -LiteralPath $sidecar -Destination (Join-Path $staging "chongsheng.db$suffix") -Force
        }
    }
    Copy-Item -LiteralPath $storageDir -Destination (Join-Path $staging 'storage') -Recurse -Force

    Compress-Archive -Path (Join-Path $staging '*') -DestinationPath $archive -CompressionLevel Optimal -Force

    $size = (Get-Item -LiteralPath $archive).Length
    Write-Host '备份完成。' -ForegroundColor Green
    Write-Host "  归档：$archive"
    Write-Host ("  大小：{0:N2} MB" -f ($size / 1MB))
} catch {
    Write-Host "备份失败：$($_.Exception.Message)" -ForegroundColor Red
    exit 1
} finally {
    if (Test-Path -LiteralPath $staging) {
        Remove-Item -LiteralPath $staging -Recurse -Force -ErrorAction SilentlyContinue
    }
}
