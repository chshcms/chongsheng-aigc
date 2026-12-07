param(
    [string]$Root = "",
    [switch]$NoBuild
)

$ErrorActionPreference = "Stop"

if (-not $Root) {
    $Root = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
}
if (-not (Test-Path (Join-Path $Root "docker-compose.yml"))) {
    Write-Error "未找到 docker-compose.yml，请确认 -Root 指向仓库根目录：$Root"
    exit 1
}

$docker = Get-Command docker -ErrorAction SilentlyContinue
if (-not $docker) {
    Write-Error "未检测到 docker，请先安装 Docker Desktop 并启动。"
    exit 1
}

Push-Location $Root
try {
    if (-not (Test-Path ".env")) {
        Copy-Item ".env.example" ".env"
        Write-Host "已从 .env.example 生成 .env，请按需修改后重新执行。"
    }

    $composeArgs = @("compose", "up", "-d")
    if (-not $NoBuild) {
        $composeArgs += "--build"
    }
    Write-Host "执行：docker $($composeArgs -join ' ')"
    & docker @composeArgs
    if ($LASTEXITCODE -ne 0) {
        Write-Error "docker compose 启动失败，请查看上方日志。"
        exit 1
    }

    $healthUrl = "http://127.0.0.1:8080/api/healthz"
    for ($i = 0; $i -lt 60; $i++) {
        try {
            $resp = Invoke-RestMethod -Uri $healthUrl -TimeoutSec 2
            if ($resp.status -eq "ok") {
                Write-Host "部署完成：$healthUrl 返回 ok"
                exit 0
            }
        } catch {
            Start-Sleep -Seconds 2
        }
    }
    Write-Error "容器已启动，但 120s 内健康检查未通过，请执行 docker compose logs server 排查。"
    exit 1
} finally {
    Pop-Location
}
