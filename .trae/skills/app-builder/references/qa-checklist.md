# 交付前检查清单

`scripts/verify.ps1` 会自动检查下列项；这里列出人工复核重点。

## manifest

- [ ] `code`、`name`、`version` 与实际应用一致
- [ ] `runtime=process` 时 `command` 指向部署目录内的可执行文件
- [ ] `menus[].path` 以 `/` 开头，与前端路由一致
- [ ] `terminalHandlers` 覆盖 h5 / wap / mp-weixin / app
- [ ] 没有 `workDir`、`routePrefix`、`entryPath`

## 后端

- [ ] 入口为 `sdk.Run("<code>", ...)`
- [ ] 所有 model 的 `TableName()` 以 `ext_<code 下划线化>_` 开头
- [ ] C 端接口使用 `sdk.RequirePrincipal`，公共接口使用 `sdk.RequireTenant`
- [ ] 查询使用 `sdk.Scope` / `sdk.OwnerScope`
- [ ] 没有 import 框架业务 module
- [ ] `AutoMigrate` 在 `sdk.Run` 回调内调用
- [ ] `go build ./cmd/<code>` 零错误

## 前端

- [ ] `mount` 时调用 `setContext(ctx)`
- [ ] 请求走 `/api/v1/client/plugins/<code>/proxy`
- [ ] 构建产出 `dist/module.mjs` + `dist/module.css`
- [ ] `vue` 已打包，未设 external

## 部署目录

- [ ] `server/data/storage/apps/<code>/manifest.json`
- [ ] `server/data/storage/apps/<code>/<code>[.exe]`
- [ ] `server/data/storage/apps/<code>/module.mjs`（有前端时）
- [ ] `server/data/storage/apps/<code>/module.css`（有样式时）

## 体验

- [ ] 空状态、加载态、错误提示齐全
- [ ] 移动端可用，按钮不溢出
- [ ] 不依赖主框架未开放的接口
