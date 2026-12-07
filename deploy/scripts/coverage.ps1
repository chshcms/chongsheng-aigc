# 崇胜 AIGC 后端覆盖率统计脚本（Windows PowerShell 5+）。
# 在 server 目录执行 go test -coverprofile=coverage.out ./internal/...，生成 coverage.html 并校验总覆盖率阈值。
# 用法：
#   powershell -ExecutionPolicy Bypass -File deploy/scripts/coverage.ps1
#   powershell -ExecutionPolicy Bypass -File deploy/scripts/coverage.ps1 -Min 80
# 覆盖率低于 -Min 时输出 WARN 并以退出码 1 结束（数值来自 go tool cover，不做任何伪造）。

[CmdletBinding()]
param(
    [int]$Min = 70,
    [string]$Root
)

$ErrorActionPreference = 'Stop'

if (-not $Root) {
    $Root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
}
if (-not (Test-Path -LiteralPath $Root -PathType Container)) {
    Write-Host "覆盖率检查失败：仓库根目录不存在：$Root" -ForegroundColor Red
    exit 1
}
$Root = (Resolve-Path -LiteralPath $Root).Path

$serverDir = Join-Path $Root 'server'
if (-not (Test-Path -LiteralPath $serverDir -PathType Container)) {
    Write-Host "覆盖率检查失败：server 目录不存在：$serverDir" -ForegroundColor Red
    exit 1
}

Push-Location -LiteralPath $serverDir
try {
    Write-Host '执行 go test -coverprofile=coverage.out ./internal/...'
    # PowerShell 5.1 会把 -flag=value 参数拆坏，这里使用空格分隔形式。
    & go test -coverprofile coverage.out ./internal/...
    if ($LASTEXITCODE -ne 0) {
        Write-Host "覆盖率检查失败：go test 退出码 $LASTEXITCODE" -ForegroundColor Red
        exit $LASTEXITCODE
    }

    $funcOutput = & go tool cover -func coverage.out 2>&1
    if ($LASTEXITCODE -ne 0) {
        Write-Host "覆盖率检查失败：go tool cover 退出码 $LASTEXITCODE" -ForegroundColor Red
        $funcOutput | ForEach-Object { Write-Host $_ }
        exit $LASTEXITCODE
    }

    $totalLine = $funcOutput | Where-Object { $_ -match '^total:' } | Select-Object -Last 1
    if (-not $totalLine) {
        Write-Host '覆盖率检查失败：未在 go tool cover 输出中找到 total 行。' -ForegroundColor Red
        exit 1
    }

    $total = $null
    if ($totalLine -match '([0-9]+(?:\.[0-9]+)?)%') {
        $total = [double]$matches[1]
    }
    if ($null -eq $total) {
        Write-Host "覆盖率检查失败：无法解析 total 覆盖率：$totalLine" -ForegroundColor Red
        exit 1
    }

    & go tool cover -html coverage.out -o coverage.html
    if ($LASTEXITCODE -ne 0) {
        Write-Host "提示：coverage.html 生成失败（go tool cover 退出码 $LASTEXITCODE）。" -ForegroundColor Yellow
    }

    Write-Host ''
    Write-Host ("当前总覆盖率：{0:N1}%（阈值 {1}%）" -f $total, $Min)
    Write-Host "  报告：$(Join-Path $serverDir 'coverage.html')"

    if ($total -lt $Min) {
        Write-Warning ("覆盖率低于阈值：{0:N1}% < {1}%" -f $total, $Min)
        exit 1
    }

    Write-Host '覆盖率达标。' -ForegroundColor Green
} finally {
    Pop-Location
}
