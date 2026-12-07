﻿param(
  [string]$Root = ""
)
$ErrorActionPreference = "Stop"

if ($Root -ne "") {
  $root = (Resolve-Path $Root).Path
} else {
  $root = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..\..")).Path
}
$runDir = Join-Path $root ".run"

if (-not (Test-Path $runDir)) {
  Write-Host "没有运行记录，无需停止。"
  exit 0
}

$files = Get-ChildItem -Path $runDir -Filter *.pid -File
if (-not $files) {
  Write-Host "没有运行记录，无需停止。"
  exit 0
}

foreach ($file in $files) {
  $procId = [int](Get-Content $file.FullName -Raw)
  $name = $file.BaseName
  try {
    if (Get-Command taskkill -ErrorAction SilentlyContinue) {
      taskkill /PID $procId /T /F | Out-Null
    } else {
      Stop-Process -Id $procId -Force -ErrorAction SilentlyContinue
    }
    Write-Host "已停止 $name（PID $procId）"
  } catch {
    Write-Host "停止 $name（PID $procId）失败：$_" -ForegroundColor Yellow
  }
  Remove-Item $file.FullName -Force -ErrorAction SilentlyContinue
}
