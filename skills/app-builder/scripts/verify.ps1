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
$server = Join-Path $root "server"
$deploy = Join-Path $server "data\storage\apps\$Code"
$srcDir = Join-Path $server "cmd\$Code"

$errors = New-Object System.Collections.Generic.List[string]

# ---- manifest ----
$manifestPath = Join-Path $deploy "manifest.json"
$manifest = $null
if (-not (Test-Path $manifestPath)) {
  $errors.Add("缺少 manifest.json：$manifestPath")
} else {
  try {
    $manifest = [System.IO.File]::ReadAllText($manifestPath) | ConvertFrom-Json
  } catch {
    $errors.Add("manifest.json 不是合法 JSON")
  }
}

if ($manifest) {
  $allowed = @(
    "code", "name", "version", "runtime", "command", "args", "entry", "healthPath",
    "timeoutSeconds", "menus", "terminalHandlers", "permissions", "dailyQuota",
    "slots", "materials", "summary", "description", "icon", "category", "author", "baseUrl"
  )
  $forbidden = @("workDir", "routePrefix", "entryPath")
  foreach ($p in $manifest.PSObject.Properties.Name) {
    if ($forbidden -contains $p) {
      $errors.Add("manifest 含废弃字段：$p")
    } elseif ($allowed -notcontains $p) {
      $errors.Add("manifest 含非白名单字段：$p")
    }
  }
  if (-not $manifest.code) {
    $errors.Add("manifest 缺少 code")
  } elseif ($manifest.code -ne $Code) {
    $errors.Add("manifest.code（$($manifest.code)）与目录名（$Code）不一致")
  }
  if (-not $manifest.name) { $errors.Add("manifest 缺少 name") }
  if (-not $manifest.version) { $errors.Add("manifest 缺少 version") }
  if ($manifest.runtime -notin @("process", "none", "http", "internal")) {
    $errors.Add("runtime 非法：$($manifest.runtime)")
  }
  if ($manifest.runtime -eq "process" -and -not $manifest.command) {
    $errors.Add("runtime=process 必须填写 command")
  }
  if ($manifest.menus) {
    foreach ($m in $manifest.menus) {
      if (-not $m.path -or $m.path -notlike "/*") {
        $errors.Add("menus.path 必须以 / 开头")
      }
    }
  }
}

# ---- 产物 ----
$exe = Join-Path $deploy "$Code.exe"
$bin = Join-Path $deploy $Code
if (-not (Test-Path $exe) -and -not (Test-Path $bin)) {
  $errors.Add("部署目录缺少可执行文件：$Code[.exe]")
}
$hasFrontend = Test-Path (Join-Path $root "web\apps\$Code\package.json")
if ($hasFrontend -and -not (Test-Path (Join-Path $deploy "module.mjs"))) {
  $errors.Add("部署目录缺少 module.mjs")
}
if ($manifest -and $manifest.entry -and -not (Test-Path (Join-Path $deploy "module.mjs"))) {
  $errors.Add("manifest.entry 指向 module.mjs，但部署目录没有该文件（无前端时请删除 entry）")
}

# ---- 前端源码：禁止原生 JS 弹窗 ----
if ($hasFrontend) {
  $webSrc = Join-Path $root "web\apps\$Code\src"
  if (Test-Path $webSrc) {
    $webFiles = Get-ChildItem -Path $webSrc -Recurse -File | Where-Object { $_.Extension -in ".vue", ".ts", ".js" }
    foreach ($f in $webFiles) {
      $ft = [System.IO.File]::ReadAllText($f.FullName)
      if ($ft -match '(?<![\w.$])(?:window\.)?(alert|confirm|prompt)\s*\(') {
        $errors.Add("前端源码禁止使用原生 JS 弹窗 alert/confirm/prompt：$($f.Name)")
      }
    }
    # 语言实时切换：自行读取 cs-site-locale 且未使用 @cs/ui/i18n 时，必须监听宿主事件 cs-site-locale-change
    $allWebText = ($webFiles | ForEach-Object { [System.IO.File]::ReadAllText($_.FullName) }) -join "`n"
    $usesUiLocale = $allWebText -match "from\s+['""]@cs/ui/i18n['""]"
    $readsSiteLocale = $allWebText -match "cs-site-locale"
    if ($readsSiteLocale -and -not $usesUiLocale -and $allWebText -notmatch "cs-site-locale-change") {
      $errors.Add("前端读取 cs-site-locale 但未监听宿主语言切换事件 cs-site-locale-change（切换站点语言必须实时更新，不能依赖刷新）")
    }
  }
}

# ---- 后端源码 ----
if (-not (Test-Path $srcDir)) {
  $errors.Add("缺少后端源码目录：$srcDir")
} else {
  $files = Get-ChildItem -Path $srcDir -Filter *.go -Recurse -File
  $text = ($files | ForEach-Object { [System.IO.File]::ReadAllText($_.FullName) }) -join "`n"

  if ($text -notmatch "sdk\.Run\(") {
    $errors.Add("后端未调用 sdk.Run")
  }
  if ($text -notmatch "sdk\.RequirePrincipal|sdk\.RequireTenant") {
    $errors.Add("后端接口未调用 sdk.RequirePrincipal / sdk.RequireTenant")
  }
  if ($text -match "internal/module/(ai|billing|tenant|iam)") {
    $errors.Add("后端引用了框架业务 module")
  }

  $prefix = "ext_" + ($Code.ToLower() -replace "[^a-z0-9]", "_") + "_"
  $tblMatches = [regex]::Matches($text, 'TableName\(\)\s*string\s*\{\s*return\s+"([^"]+)"')
  if ($tblMatches.Count -eq 0) {
    $errors.Add("未找到 TableName() 定义")
  }
  foreach ($m in $tblMatches) {
    $table = $m.Groups[1].Value
    if (-not $table.StartsWith($prefix)) {
      $errors.Add("表名 $table 未以 $prefix 开头")
    }
  }
}

# ---- 结果 ----
if ($errors.Count -gt 0) {
  Write-Host "自检失败：" -ForegroundColor Red
  foreach ($e in $errors) { Write-Host "  - $e" -ForegroundColor Red }
  exit 1
}

Write-Host "自检通过：$Code" -ForegroundColor Green
