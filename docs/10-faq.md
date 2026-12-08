# 常见问题

## 部署与启动

### 本地启动最少需要哪些依赖？

只需要 Go 1.23+。后端默认使用 SQLite，模型厂商、Redis、对象存储与向量库都有 Mock 或降级路径。

### 启动报 `bind: address already in use` 怎么办？

默认端口 `:8080` 被占用。可用 `CS_HTTP_ADDR=:8090` 覆盖，或关闭占用进程。前端代理地址通过 `VITE_PROXY_TARGET` 指向新端口。

### 可以不用 SQLite，直接用 Postgres 吗？

可以。设置：

```bash
CS_DB_DRIVER=postgres
CS_DB_DSN="host=127.0.0.1 user=cs password=*** dbname=chongsheng sslmode=disable"
```

首次启动会自动执行迁移。生产环境请同时配置 Redis 与对象存储。

### 启动时提示 JWT 或主密钥不合法？

`jwt.secret` 至少 32 字节；`crypto.master_key` 必须是 32 字节明文或 32 字节的 base64。默认值仅用于开发，生产必须替换。

## 账号与权限

### 演示账号是什么？

首次启动会写入：平台管理员 `admin / Admin@123456`，演示租户管理员手机号 `13800000000 / Admin@123456`。生产环境请立即修改。

### 为什么登录后菜单为空？

菜单由各模块 `Menus()` 注册后在启动时同步。请确认该账号的角色已分配对应权限（如 `admin:app:view`），必要时在「角色权限」中重新保存以触发菜单重建。

### 三种租户隔离模式怎么选？

- 共享库：默认，适合大多数 SaaS 租户，成本最低。
- 独立库：数据物理隔离，适合强合规客户。
- 平台库：中小租户共用平台库但逻辑隔离，适合快速开通。

## AI 能力

### 没有厂商密钥能跑通对话吗？

可以。平台内置 Mock 模型与演示厂商，用于本地联调；真实调用需在平台后台配置厂商密钥与模型。

### 知识库检索为什么有时只有关键词命中？

当向量化失败、未配置嵌入模型或外部向量库不可用时，检索会自动降级为关键词 + 数据库 JSON 向量，响应中的 `mode` 会体现当前模式。

### Qdrant / pgvector 如何启用？

```bash
CS_VECTOR_DRIVER=qdrant
CS_QDRANT_URL=http://localhost:6333

# 或（仅 Postgres）
CS_VECTOR_DRIVER=pgvector
```

pgvector 需要在 Postgres 中允许创建 `vector` 扩展。初始化失败时自动降级为数据库 JSON 向量。

## 应用市场

### 官方 Registry 同步失败怎么办？

先调用 `GET /api/platform/apps/registry/status` 查看 `lastError`。常见原因：

- `CS_MARKET_REGISTRY_URL` 或密钥未配置
- 站点 ID / License 不被 Registry 接受
- 目录签名校验失败（密钥不一致）

远程失败时会回退 `CS_MARKET_CACHE_DIR`（默认 `data/market`）下的缓存；没有缓存则同步失败，但不会阻塞服务启动。

### 应用包导入提示签名校验失败？

打包与导入必须使用同一 `APP_PACKAGE_SECRET`。请使用与应用包对应的构建命令重新打包，并确保构建环境中注入同一密钥。

### 示例应用的 ESM 契约是什么？

应用模块导出 `mount(el, ctx)`，返回清理函数：

```js
export function mount(el, ctx) {
  // ctx.app.install.settings 为租户安装配置
  return () => {
    // 卸载时清理事件与定时器
  }
}
```

## 页面装修

### 站点遇到未知物料会报错吗？

不会。渲染端会保留未知物料并显示占位提示，避免新版本物料导致旧站点白屏。共享 Schema 与物料定义位于 `web/packages/page-schema`。

### 装修保存后空白或顺序错乱？

确认前端与后端版本一致；历史页面数据可能缺少 `id`/`props`，渲染端会自动规范化。若仍异常，可在装修器中重新拖拽排序并发布新版本。

## 前端

### 前端请求 404 或跨域？

开发环境检查 Vite 代理与 `VITE_PROXY_TARGET`；生产环境确保网关把 `/api` 与 `/storage` 转发到后端，并将站点域名加入 `CS_HTTP_CORS_ORIGINS`（逗号分隔）。

### uni-app x 页面数据从哪里来？

服务器地址来自 `web/apps/uni/utils/config.local.uts` 的 `SERVER_ORIGIN`（该文件被 `.gitignore` 忽略，首次使用需复制 `config.local.example.uts` 并填写域名），站点标识默认 `demo`。页面调用 `GET /site/pages/:key`，接口不可用时展示演示内容。

## 开发与贡献

### 提交 PR 前必须跑哪些检查？

```bash
cd server && gofmt -l . && go build ./... && go test ./internal/...
cd web && pnpm -r typecheck
cd web && pnpm --filter @cs/admin build:tenant && pnpm --filter @cs/site build
```

提交前请确保上述检查全部通过。

### 如何报告安全问题？

请勿公开提交 Issue，避免漏洞细节被公开利用；请通过私密渠道联系维护者。

### 文档站如何本地预览？

```bash
cd docs
pnpm install
pnpm docs:dev
```
