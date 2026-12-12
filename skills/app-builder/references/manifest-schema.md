# manifest.json 字段规范

manifest 位于 `server/data/storage/apps/<code>/manifest.json`，导入时写入 `app.manifest_json`。
只允许下列字段，任何额外字段都会被自检脚本拒绝。

## 白名单

| 字段 | 类型 | 必填 | 默认 / 说明 |
| --- | --- | --- | --- |
| `code` | string | ✅ | 应用唯一标识，小写字母开头，允许数字和连字符 |
| `name` | string | ✅ | 显示名 |
| `version` | string | ✅ | 语义化版本；新建应用初版固定 `1.0.0` |
| `runtime` | string | ✅ | `process` 子进程；`none` 纯前端；`http` 远程；`internal` 内网 |
| `command` | string | process 必填 | 可执行文件，相对部署目录，如 `./my-app` |
| `args` | string[] | 可选 | 子进程启动参数 |
| `entry` | string | 可选 | 前端入口；省略时导入阶段自动补 `/storage/apps/<code>/module.mjs` |
| `healthPath` | string | 可选 | 健康检查路径，默认 `/healthz` |
| `timeoutSeconds` | number | 可选 | 单次代理超时，默认 5 |
| `menus` | object[] | 推荐 | `{ key, title, path, icon?, permission?, admin? }`，`path` 以 `/` 开头 |
| `terminalHandlers` | object | 推荐 | 各终端渲染方式，见下 |
| `permissions` | string[] | 可选 | 权限码，导入时注册到 IAM |
| `dailyQuota` | number | 可选 | 每日调用上限 |
| `slots` | string[] | 可选 | 宿主扩展位 |
| `materials` | object[] | 可选 | 装修物料 `{ type, label, group? }` |
| `summary` | string | 可选 | 一句话简介 |
| `description` | string | 可选 | 详细描述 |
| `icon` | string | 可选 | Element Plus 图标名 |
| `category` | string | 可选 | 分类 |
| `author` | string | 可选 | 作者 |
| `baseUrl` | string | 可选 | 仅 `http` / `internal` / 显式端口的 `process` 使用 |

## 禁止字段

以下字段已废弃，运行时不再读取，写入会被自检脚本拒绝：

- `workDir` — 启动目录由宿主按 `<storageRoot>/apps/<code>` 推导
- `routePrefix` — 业务路由由子进程自行分组，宿主统一走 `/plugins/<code>/proxy`
- `entryPath` — 前端入口以 `entry` 为准，数据库 `entry_path` 由导入流程生成

## 菜单与后台管理页

`menus` 同时承载站点菜单与租户后台管理页：

- 不写 `admin`（或 `admin: false`）：站点菜单，注册到站点侧边栏与路由。
- `admin: true`：租户后台管理页，不进入站点菜单；租户后台「应用列表」会在应用卡片上显示「管理」入口，进入 `/apps/manage/<code>` 后按菜单渲染。
- 同一应用可以同时声明站点菜单和多个管理菜单；管理菜单多于 1 个时，租户后台自动在页面顶部生成 TAB 切换。
- 管理菜单的 `key` 会作为 `PluginContext.view` 下发给插件前端，插件据此渲染对应管理页面；`key` 变更即前端分支键变更。
- `path` 仅作标识与后台展示，管理页实际路由由宿主统一接管。

```json
{
  "menus": [
    { "key": "todo", "title": "团队待办", "path": "/todo", "icon": "List" },
    { "key": "records", "title": "创作记录", "path": "/todo/records", "admin": true },
    { "key": "templates", "title": "模板管理", "path": "/todo/templates", "admin": true }
  ]
}
```

注意：管理菜单不能替代站点菜单；只有后台管理需求、没有站点页面的应用，`menus` 全部标记 `admin: true` 即可，站点侧不会出现入口。

## terminalHandlers

```json
{
  "h5":        { "renderer": "native" },
  "wap":       { "renderer": "native" },
  "mp-weixin": { "renderer": "webview", "url": "/my-app" },
  "app":       { "renderer": "webview", "url": "/my-app" }
}
```

- H5 / WAP：`native`，宿主动态 import `entry`
- 小程序 / APP：`webview`，`url` 填 H5 相对路径

## 完整示例

```json
{
  "code": "todo-board",
  "name": "团队待办",
  "icon": "List",
  "category": "效率",
  "summary": "团队任务分组与提醒",
  "version": "1.0.0",
  "runtime": "process",
  "command": "./todo-board",
  "menus": [
    { "key": "todo", "title": "团队待办", "path": "/todo", "icon": "List" }
  ],
  "terminalHandlers": {
    "h5": { "renderer": "native" },
    "wap": { "renderer": "native" },
    "mp-weixin": { "renderer": "webview", "url": "/todo" },
    "app": { "renderer": "webview", "url": "/todo" }
  }
}
```

`entry`、`healthPath`、`timeoutSeconds` 均可省略，使用默认值。
