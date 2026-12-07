# 04 · 页面装修（可视化 DIY）

## 1. 目标与边界

- 租户运营在后台**拖拽**搭建用户端页面，**无需发版**即可上线，支持多端一致渲染。
- 覆盖端：**用户端 H5、微信小程序**；PC Web 复用 H5 渲染器做响应式布局（宽屏容器 + 栅格）。
- 不在 v1：任意 HTML/CSS 注入、自由画布绝对定位（v1.1 可加「自由布局」物料）、多语言页面版本。

### 1.1 核心概念

| 概念 | 说明 |
| --- | --- |
| 页面 `page` | 逻辑页面：`home` 首页、`tabbar` 底部导航、`custom` 自定义页、`detail` 详情模板 |
| 草稿 `draft` | 编辑中的 Schema，自动保存，仅预览可见 |
| 版本 `version` | 发布快照，不可变，可回滚 |
| 物料 `material` | 可拖拽组件，含属性 Schema、默认值、端支持、插槽 |
| 数据源 `dataSource` | 页面级数据请求定义（API / 静态 / 上下文），供物料绑定 |
| 动作 `action` | 交互行为（跳转、请求、AI 对话、分享等） |
| 模板 `template` | 可复用的页面整包（行业模板），一键套用 |
| 端 `target` | `h5` / `mp-weixin` / `pc` |

---

## 2. 页面 Schema（v1）

### 2.1 完整示例

```json
{
  "schemaVersion": 1,
  "page": {
    "code": "home",
    "name": "首页",
    "type": "home",
    "title": "崇胜AIGC",
    "targets": ["h5", "mp-weixin", "pc"],
    "config": {
      "background": "#F6F7FB",
      "navigation": { "style": "transparent", "title": "崇胜AIGC", "showBack": false },
      "safeArea": true,
      "pullRefresh": true,
      "share": { "title": "崇胜AIGC", "path": "/pages/home/index" }
    },
    "seo": { "keywords": "AI,助手", "description": "一站式 AI 服务平台" }
  },
  "dataSources": [
    {
      "id": "ds_banner",
      "type": "api",
      "request": { "method": "GET", "url": "/api/v1/client/banners", "params": { "position": "home" } },
      "cache": { "ttl": 60, "staleWhileRevalidate": true },
      "mock": { "data": [{ "id": "1", "image": "https://cdn/img1.png", "link": "/pages/chat/index" }] }
    },
    {
      "id": "ds_user",
      "type": "context",
      "path": "user.profile"
    }
  ],
  "tree": [
    {
      "id": "n_banner",
      "type": "banner",
      "name": "轮播图",
      "props": { "items": "{{ ds_banner.data }}", "height": 160, "radius": 12, "autoplay": true },
      "style": { "margin": "12px 16px", "padding": "0" },
      "events": {
        "itemClick": [{ "action": "navigate", "args": { "url": "{{ item.link }}" } }]
      }
    },
    {
      "id": "n_grid",
      "type": "icon-grid",
      "name": "功能入口",
      "props": {
        "columns": 4,
        "items": [
          { "icon": "chat", "text": "AI 对话", "url": "/pages/chat/index" },
          { "icon": "book", "text": "知识库", "url": "/pages/kb/index" },
          { "icon": "user", "text": "我的", "url": "/pages/mine/index" }
        ]
      },
      "style": { "margin": "0 16px" }
    },
    {
      "id": "n_container",
      "type": "container",
      "name": "容器",
      "props": { "direction": "column", "gap": 12 },
      "style": { "padding": "16px" },
      "children": [
        {
          "id": "n_notice",
          "type": "notice",
          "props": { "text": "新用户注册赠送 100 万 Token", "scrollable": true },
          "visible": "{{ ds_user.data.loggedIn === false }}",
          "style": { "margin": "0 0 12px 0" }
        },
        {
          "id": "n_card",
          "type": "card",
          "props": { "title": "今日推荐", "desc": "AI 助手帮你高效完成工作" },
          "events": {
            "click": [{ "action": "ai.chat", "args": { "agentId": "agt_default" } }]
          }
        },
        {
          "id": "n_weather",
          "type": "weather-card",
          "props": { "city": "{{ ds_user.data.city || '杭州' }}" },
          "source": { "appId": "com.cs.app.weather" }
        }
      ]
    }
  ]
}
```

### 2.2 字段说明

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `schemaVersion` | 是 | 当前为 `1`；渲染器按版本路由，保证旧页面可渲染 |
| `page.code` | 是 | 租户内唯一，用户端通过 code 获取页面 |
| `page.targets` | 是 | 需渲染的端列表，渲染器据此过滤不支持物料 |
| `dataSources[]` | 否 | 页面级数据定义，按需请求，可缓存与 mock |
| `tree[]` | 是 | 组件树，支持嵌套（仅容器类物料可有 `children`） |
| `props` | 是 | 物料属性，值可以是字面量或表达式字符串 `{{ }}` |
| `style` | 否 | 受限样式（`margin/padding/background/radius/border/flex/gap/width/height` 白名单） |
| `visible` | 否 | 表达式，返回 false 时不渲染（仍在树中保留配置） |
| `events` | 否 | 事件 → 动作列表 |
| `source` | 否 | 插件物料归属，渲染器据此从插件注册表解析 |

### 2.3 表达式规范

- 语法：`{{ 表达式 }}`，仅允许**受限表达式**（属性访问、比较、逻辑运算、字面量、少量内置函数），由自研求值器解析 AST，**不使用 `eval` / `new Function`**。
- 上下文：`page.*`、`user.*`、`ds_{id}.data`、`item`（列表子项）、`env.*`（端、版本、屏幕宽度）。
- 内置函数白名单：`len`、`upper`、`lower`、`round`、`formatDate`、`default(value, fallback)`。
- 表达式异常：渲染降级为物料默认值，并上报一条前端日志（不阻塞页面）。

---

## 3. 物料协议

### 3.1 定义文件 `material.json`

```json
{
  "type": "card",
  "name": "图文卡片",
  "group": "content",
  "icon": "card",
  "version": 1,
  "platforms": { "h5": true, "mp-weixin": true, "pc": true },
  "defaultProps": {
    "title": "标题",
    "desc": "描述文字",
    "image": "",
    "actionText": "查看详情",
    "layout": "left-right"
  },
  "propsSchema": {
    "type": "object",
    "properties": {
      "title": { "type": "string", "title": "标题", "maxLength": 40 },
      "desc": { "type": "string", "title": "描述", "format": "textarea", "maxLength": 120 },
      "image": { "type": "string", "title": "图片", "format": "image" },
      "actionText": { "type": "string", "title": "按钮文案" },
      "layout": { "type": "string", "title": "布局", "enum": ["left-right", "top-bottom"] }
    }
  },
  "styleSchema": {
    "supports": ["margin", "padding", "background", "radius"]
  },
  "slots": [],
  "dataBindings": ["title", "desc", "image"],
  "events": ["click"],
  "maxInstances": 0
}
```

### 3.2 物料能力约定

| 项 | 约定 |
| --- | --- |
| 属性面板 | 由 `propsSchema`（JSON Schema 子集）**自动生成**表单，新增物料无需改装修器 |
| 图片字段 | `format: "image"` 自动使用素材库选择器（支持上传、裁剪、CDN） |
| 数据绑定 | `dataBindings` 声明哪些字段可绑定数据源，UI 提供可视化选择器 |
| 端差异 | `platforms` 声明支持端；不支持时装修器提示且渲染端跳过 |
| 版本 | 物料 `version` 递增表示 Schema 兼容变更；破坏性变更需新 `type` |
| 限制 | `maxInstances` 限制单页实例数（如 0 表示不限） |

### 3.3 注册与解析

```ts
// 物料注册表（H5 / PC）
export interface MaterialRegistry {
  register(def: MaterialDefinition, comp: Component): void
  get(type: string, target: Target): MaterialDefinition | undefined
  list(target: Target): MaterialDefinition[]
}

// 渲染解析优先级：内置物料 → 插件物料（按 appId/source）→ 占位组件
```

uni-app x 侧物料注册结构相同，组件实现为 uvue 组件；两套实现共享 `props` 语义与 `material.json`。

### 3.4 内置物料清单（v1）

| 分组 | 物料 | 说明 |
| --- | --- | --- |
| 基础 | 页面容器、单列/双列/横滑容器、分割线、辅助空白 | 布局骨架 |
| 展示 | 轮播图、图片、图文卡片、公告、标题、富文本、视频、标签、倒计时 | - |
| 导航 | 图标宫格、Tab 切换、悬浮按钮、底部导航（自定义 TabBar） | - |
| 业务 | 搜索框、列表（可分页）、表单、优惠券、订单卡片、用户卡片 | 数据源绑定 |
| 媒体 | 图片画廊 / 瀑布流、视频播放器、音频播放器、作品卡片、生成进度卡 | 资产与任务绑定 |
| AI | AI 对话入口、对话窗口、推荐问题、模型选择器、生图入口、生视频入口、配音入口 | 对接 AI 网关与任务 |
| 插件 | 插件物料（由 manifest 声明，运行时注册） | 如天气卡片 |

---

## 4. 装修器（租户后台）

### 4.1 界面结构

```
┌────────────────────────────────────────────────────────────┐
│ 顶部栏：页面选择 | 设备(h5/mp/pc) | 撤销/重做 | 预览 | 发布   │
├──────────────┬─────────────────────────┬───────────────────┤
│ 物料面板      │ 画布（选中框 + 拖拽插入） │ 属性面板           │
│ - 搜索        │                         │ - 属性（自动表单）  │
│ - 分组折叠    │  手机模拟框（375x812）    │ - 样式              │
│ - 拖拽源      │  层级线 + 组件悬浮工具条  │ - 数据绑定          │
│ - 页面/模板   │                         │ - 事件与动作        │
├──────────────┴─────────────────────────┴───────────────────┤
│ 底部：页面层级树（拖拽排序 / 嵌套 / 显示隐藏 / 锁定）           │
└────────────────────────────────────────────────────────────┘
```

### 4.2 交互与实现要点

| 能力 | 实现 |
| --- | --- |
| 拖拽 | 自研 Pointer 事件拖拽；落点算法基于节点矩形计算「前/后/内部」三种插入位；容器内显示插入线 |
| 嵌套 | 仅声明 `slots` 的容器接受子节点；拖拽时校验合法父节点 |
| 选中 | 画布 ↔ 层级树双向同步；支持 `Esc` 取消、`Delete` 删除、`Ctrl/Cmd+Z` 撤销、`Ctrl/Cmd+Shift+Z` 重做 |
| 撤销重做 | 命令模式（`AddNodeCommand` / `MoveNodeCommand` / `UpdatePropCommand`…），栈深 50，批量属性编辑合并为一条 |
| 自动保存 | 300ms 防抖 + 每 30s 强制保存；冲突时提示「有新版本」 |
| 预览 | 生成一次性 `previewToken`（5 分钟），H5 新窗口 / 小程序扫码预览 |
| 多端预览 | 同一 Schema 渲染；小程序端通过页面 `?previewToken=` 拉取草稿 |
| 复制粘贴 | 序列化子树，生成新 ID；支持跨页面粘贴（同租户） |
| 快捷键 | `Ctrl+C/V/D`、方向键微调样式、`Shift+点击` 多选（v1.1） |

### 4.3 属性面板自动生成

```
propsSchema(JSON Schema 子集)
 → 字段映射：
   string                → 输入框
   string + format:textarea → 多行输入
   string + format:image    → 素材选择器
   string + format:color    → 取色器
   number                → 数字输入 / 滑块（有 min/max）
   boolean               → 开关
   enum                  → 下拉 / 分段控件
   array<object>         → 可增删排序的列表（如轮播项）
   object                → 折叠分组
 → 联动：dependsOn 控制显示与重置
```

### 4.4 技术结构

```text
web/packages/page-designer/
├── core/            # 文档模型：PageDocument、命令、选区、校验、序列化
├── canvas/          # 画布、拖拽、落点、缩放、设备壳
├── panels/          # 物料面板、属性面板（Schema 表单）、层级树
├── preview/         # 预览渲染（复用 renderer）
├── bridge/          # 与后端 API、素材库、模板市场交互
└── index.ts
```

状态独立于 Pinia 全局 store（装修器内自持 store），避免污染后台其他模块；通过 `onBeforeRouteLeave` 触发保存确认。

---

## 5. 多端渲染器

### 5.1 渲染流程

```text
获取页面：GET /api/v1/client/pages/{code}?target=h5|mp-weixin
 → 校验 schemaVersion → 加载数据源（并行，失败降级 mock/空态）
 → 递归渲染 tree：
     resolve(type, source) → 物料组件 → 计算 props（表达式求值）→ 计算 style
     → visible 判定 → 绑定事件 → 渲染 children
 → 页面级能力：下拉刷新、骨架屏、分享、埋点、错误边界
```

### 5.2 H5 / PC 渲染器（`@cs/page-renderer-vue`）

```ts
// 伪代码
export function RenderNode(props: { node: SchemaNode; ctx: RenderContext }) {
  const def = registry.get(props.node.type, props.ctx.target)
  if (!def) return h(Placeholder, { node: props.node })
  const visible = evaluate(props.node.visible, props.ctx) !== false
  if (!visible) return null
  const p = resolveProps(props.node.props, props.ctx)      // 表达式 + 默认值
  const s = resolveStyle(props.node.style, props.ctx)      // 白名单过滤
  const on = bindEvents(props.node.events, props.ctx)
  return h(def.component, { ...p, style: s, ...on }, () =>
    props.node.children?.map(c => h(RenderNode, { node: c, ctx: props.ctx }))
  )
}
```

- PC 适配：`ctx.viewport = { w, isPC }`，物料通过 `useViewport()` 自适应；页面根容器使用响应式栅格（H5 最大宽度 750 居中 / PC 1200 居中）。
- 错误边界：单物料抛错只替换该物料为占位块并上报，不影响整页。
- 性能：物料组件 `defineAsyncComponent` 懒加载（首屏关键物料同步）；长列表虚拟滚动；图片懒加载 + `srcset`。

### 5.3 小程序渲染器（uni-app x）

| 差异点 | 方案 |
| --- | --- |
| 组件实现 | `@cs/uni-materials` 每个物料一对实现（H5 分支可用普通 CSS，MP 分支用 uvue 兼容子集） |
| 样式限制 | 禁用 `backdrop-filter`、复杂伪元素、CSS 变量级联；统一 flex + 基础属性，单位为 `rpx`/`px` 换算 |
| 自定义字体 | 仅使用系统字体 + 图标字体（CDN 需配置 downloadFile 域名） |
| 长列表 | `scroll-view` + 分页 + 骨架屏，避免一次性渲染 > 200 节点 |
| 富文本 | 使用 `rich-text`，禁止任意 HTML 注入；复杂排版降级为图片（v1.1） |
| 事件 | 统一 `@tap`，映射装修器 `click` 动作 |
| 表达式 | 同一求值器（TS 实现，无宿主依赖） |

### 5.4 自定义 TabBar（动态装修）

小程序原生 TabBar 为编译期配置，因此采用**自定义 TabBar**：

```json
// app.json
{ "tabBar": { "custom": true, "list": [{ "pagePath": "pages/home/index" }, { "pagePath": "pages/mine/index" }] } }
```

- 用户端以单页 Shell + 自绘 TabBar 组件实现，TabBar 配置（图标/文案/跳转）由 `page.type=tabbar` 的 Schema 驱动。
- H5 端同构：底部固定栏 + 安全区适配；PC 端转为顶部导航或侧边导航（同一配置，不同布局）。
- 页面切换使用 `uni.switchTab` 需真实 tabBar 页面；因此固定 3~5 个 `pages/tab-*` 空壳页，内部渲染装修内容，避免动态增删页面。

---

## 6. 数据源与动作

### 6.1 数据源类型

| 类型 | 说明 | 示例 |
| --- | --- | --- |
| `api` | 调用用户端 API（需登录的自动带 Token） | 轮播、列表、详情 |
| `static` | 静态数据（编辑器内配置） | 公告、FAQ |
| `context` | 读取运行时上下文 | `user.profile`、`env`、`route.params` |
| `app` | 读取已启用应用的数据（受权限控制） | 天气、积分 |

缓存策略：页面级 `ttl` + `staleWhileRevalidate`；同一请求 5 秒内去重；失败时展示上次缓存（带提示）与空态。

### 6.2 动作 DSL

```json
{
  "action": "navigate",
  "args": { "url": "/pages/chat/index", "mode": "push" }
}
```

| 动作 | 说明 |
| --- | --- |
| `navigate` | 页面跳转（`push`/`redirect`/`switchTab`/`reLaunch`/`webview`） |
| `ai.chat` | 拉起 AI 对话（可指定 agentId、预置问题） |
| `ai.generate` | 拉起创作页或直接创建生成任务（`capability=image\|video\|audio`，携带预设参数与模板） |
| `api.call` | 调用接口（带 loading、成功提示、结果写入上下文） |
| `toast` / `dialog` | 提示与确认 |
| `copy` | 复制文本 |
| `share` | 分享（小程序 `open-type=share`，H5 复制链接） |
| `login` | 触发登录流程 |
| `scrollTo` | 滚动到指定节点 |
| `track` | 埋点上报 |

动作执行器统一在渲染上下文，失败不抛全局异常；`api.call` 支持串行链（动作数组）。

### 6.3 已实现能力（共享包）

| 能力 | 位置 | 说明 |
| --- | --- | --- |
| 表达式 | `@cs/page-schema` `expressions.ts` | `{{ path }}` 插值、`visibleIf` 条件（比较/布尔/括号，无 eval，异常降级为 false） |
| 动作 DSL | `actions.ts` | `navigate` / `openUrl` / `toast` / `copy` / `call`，URL 白名单校验 |
| 数据源 | `datasource.ts` | `static` / `api` 归一与解析，失败返回 null |
| 物料注册表 | `registry.ts` | 内置 17 个物料 + 插件物料注册/注销，`resolveMaterial` 统一解析 |
| 插件前端契约 | `@cs/plugin-contract` | manifest 宽松校验、`PluginHost` 单例（路由/菜单/插槽/物料）、ESM 加载与 dispose |
| 错误边界 | 站点 `BlockRenderer` | `onErrorCaptured` 捕获区块异常并降级提示，不白屏 |
| 装修器 | 租户后台「页面装修」 | 图层列表、拖拽排序、撤销重做、2.5s 自动保存、灰度发布、另存为、插件物料合并 |

发布接口支持 `grayPercent`（1-100）：小于 100 时按访客稳定哈希分流，前台响应 `gray: true` 且版本号 +1；全量发布才写入 `published_json` 并生成版本快照。

---

## 7. 发布、版本与模板

### 7.1 发布流程

```mermaid
flowchart LR
    A["草稿保存"] --> B["发布前校验"]
    B -->|不通过| A
    B -->|通过| C["生成 page_version 快照"]
    C --> D["切换 current_version"]
    D --> E["清除 CDN 缓存 / 推送变更"]
    E --> F["用户端按新版本渲染"]
    C --> G["支持一键回滚到历史版本"]
```

**发布前校验**：Schema JSON Schema 校验、物料存在性与端支持、表达式语法、必填属性、图片资源可访问、页面 code 冲突、TabBar 数量 2~5。

### 7.2 版本与灰度

| 能力 | 说明 |
| --- | --- |
| 历史版本 | 保留最近 20 个版本（可配），可查看差异、回滚 |
| 灰度 | 按租户内用户比例/标签/端灰度，配置 `gray` 规则，命中则返回灰度版本 |
| 定时发布 | 指定时间生效（任务调度切换版本指针） |
| 审计 | 记录发布人、时间、版本号、变更摘要 |

### 7.3 模板市场

- 平台维护行业模板（页面整包 + 素材占位），租户一键套用生成新页面（深拷贝 + 新 ID）。
- 租户可保存自有页面为模板，供本租户复用。
- 模板同样走 schema 校验与版本管理。

---

## 8. 缓存与性能

| 层 | 策略 |
| --- | --- |
| 页面 Schema | 服务端 Redis 缓存（tenant + code + version），发布时主动失效；CDN 缓存 60s + ETag |
| 数据源 | 客户端内存缓存 + 本地存储（关键数据），按 ttl 失效 |
| 图片 | CDN + WebP + 响应式尺寸；素材上传时自动压缩生成多规格 |
| 渲染 | 首屏物料同步、其余异步；节点数 > 300 时提示拆分页面 |
| 打包 | 小程序分包（主包仅首页 + 登录 + 基础组件），装修物料按分组分包 |

---

## 9. 与插件物料集成

1. 插件 manifest 声明 `materials`，入住物料面板「应用物料」分组。
2. 前端模块的 `setup(host)` 中调用 `host.designer.registerMaterial(def, comp)` 与渲染器注册。
3. 未启用该应用的租户：物料不可见；历史页面含该物料时渲染占位并提示「应用未启用」。
4. 插件禁用/卸载：保留 Schema 节点，渲染降级为占位，重新启用后自动恢复。

---

## 10. 安全

| 风险 | 对策 |
| --- | --- |
| 恶意表达式 | 自研 AST 求值，无 `eval`；禁用 `window`/`globalThis`/原型链访问；执行超时 50ms |
| 任意跳转 | `navigate` 仅允许站内路径与配置的 webview 白名单域名 |
| 富文本 XSS | 富文本物料渲染前做 HTML 白名单清洗（标签/属性），H5 与 MP 一致 |
| 图片/资源 | 仅允许本租户素材库与白名单 CDN 域名 |
| 越权编辑 | 页面归属租户强校验；预览 token 一次性、绑定租户与页面 |
| 数据泄露 | 数据源接口鉴权；响应字段按租户配置过滤；禁止在页面 Schema 中存密钥 |

---

## 11. 验收要点（P6）

1. 拖拽新增/排序/嵌套/删除物料，撤销重做 50 步内正确。
2. 属性面板由 `propsSchema` 自动生成，含图片选择与列表项增删排序。
3. H5 与微信小程序渲染同一 Schema，视觉差异仅限平台容器与系统组件。
4. 发布 → 用户端 30s 内生效（CDN 缓存可控）；回滚 1 次点击完成。
5. 插件物料可注册、可拖拽、可渲染，应用禁用后降级占位。
6. 自定义 TabBar 支持 2~5 项动态配置，切换无白屏。
7. 页面 Schema ≤ 100KB 时，H5 首屏 TTI < 2s（4G 模拟）。
