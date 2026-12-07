# 应用界面 UI JSON 通用渲染方案

## 背景与目标

当前「应用容器」`appView` 是一个不透明的整块界面：后台要么用 iframe 内嵌真实页面（依赖安装/登录、新增应用无法预览），要么用写死的示意骨架，导致后台装修与用户端显示不一致。

目标：每个应用自带一套结构化的 UI JSON（区块列表，描述布局、区块顺序与样式），后台画布、PC 站点、WAP 三端都基于同一份 JSON 渲染。新增应用只需提供 JSON 即可装修与上线，后台不再使用 iframe，也不再写死各应用界面。

已确认的产品约束：

1. 应用提供默认 UI JSON，租户可在装修页覆盖/修改，覆盖结果随装修页保存。
2. 后台画布为同一份 JSON 的静态预览：零网络请求、不可提交、作品用占位、不依赖应用是否安装。
3. WAP（uni-app）本期一起接入。
4. 用户端保留真实交互能力（对话、生图、视频、音乐、配音）。

## 核心设计

### 1. UI JSON 形态

复用现有装修区块 schema，不新造渲染体系。

- `page-schema/types.ts` 新增 `AppUISchema { version: 1; blocks: PageBlock[] }`。
- 应用 UI JSON 的区块来源：
  - 系统物料（hero/richText/image/gallery/notice 等）：沿用现有物料与样式字段。
  - 应用专属物料 `app:<code>:<name>`：在现有 `view: 'chips' | 'works'` 基础上新增 `view: 'composer'`，代表应用的真实交互区（输入框、模型/音色等参数、提交按钮）。
  - `composer` 的 props 约定：`title/placeholder/action/options[]`（参数项声明，含 label、类型）与 `style`；实际交互由各端按应用编码挂载现有应用视图实现。
- `appMaterials.ts` 新增：
  - `BUILTIN_APP_UI`：chat/image/video/music/speech 五套默认 UI JSON（composer + 推荐 chips + 作品 works，按各应用能力组合）。
  - `defaultAppUI(code, terminal)`：返回深拷贝的默认 JSON。
  - `appComposerType(code)` 等辅助函数，沿用 `appMaterialType` 规则。

### 2. 存储与覆盖（默认 + 可覆盖）

- 默认值：内置应用取 `BUILTIN_APP_UI`；插件应用取 `manifest.ui`（`plugin-contract` 的 manifest 已允许携带未知字段，新增类型声明并在 `parsePluginManifest` 中透传即可，无需服务端改表）。
- 覆盖：`appView.props.ui` 保存该应用 UI JSON 的租户快照，随应用装修页（`app-<code>`）一起存库。
- 渲染优先级：`appView.props.ui`（租户覆盖）→ `manifest.ui`（应用默认）→ `BUILTIN_APP_UI` → 兜底（仅有 composer 的最小结构）。
- 重置：装修编辑器提供「恢复应用默认界面」，即清空 `props.ui`。
- 新建应用装修页时不再默认附加 chips（改为 `defaultAppPageBlocks` 直接物化默认 UI JSON 快照到 `props.ui`，或留空走默认解析），避免重复。

### 3. 三端渲染

- 共享展示组件（后台静态 + 站点外壳复用）：
  - `@cs/ui` 新增 `AppUIRenderer.vue`：输入 `blocks + appCode + terminal + interactive=false`，系统块委托现有 `DecoBlockView`，`chips/works/composer` 渲染静态结构（works 用占位网格，composer 用输入框外壳 + 参数 + 按钮）。
  - `@cs/ui` 新增 `AppComposerShell.vue`：纯展示外壳，site 端通过插槽注入真实交互视图。
- PC 站点：
  - `BlockRenderer.vue` 的 `appView` 分支改为：解析出 UI JSON 后用新 `AppUIView.vue` 渲染；`app:*` 的 `composer` 区块挂载 `builtinViewOf`/`AppModuleView` 现有组件，保留真实交互；`chips/works` 复用现有 `AppMaterialView`。
  - 无 `props.ui` 的历史页面保持原逻辑（兼容旧数据），编辑器提供「升级为新版应用界面」按钮，将默认 JSON 物化并迁移同类型物料的自定义内容。
- 后台画布：
  - `AppBlockPreview.vue` 的 `appView` 分支删除 iframe/live 与写死的 `app-shell`，改为 `AppUIRenderer`（静态，零请求）；`editor.vue` 删除 `liveAppCodes`/`appPreviewLive` 与 `:live` 透传，保留容器样式特例（`blockCss` 的 appView padding/背景）。
  - 选中 `appView` 时右侧检查器新增「应用界面」面板：按序列出 UI JSON 区块，支持增删、上下移、编辑各区块 props/style（复用现有字段渲染 `fieldsOf`），改动写回 `props.ui`。
- WAP：
  - `detail.uvue` 优先按 `ui.blocks` 渲染：`composer` 就地挂现有 `chat-view/image-view/video-view/music-view/speech-view`，其余区块交给 `cs-page-renderer`；无 `props.ui` 回退现有 `splitBlocks` 逻辑。
  - `cs-page-renderer.uvue` 新增 `app:*:works` 的渲染（复用作品分页接口/占位）与 `composer` 静态占位（仅当无对应应用视图时）。

### 4. 兼容与清理

- 旧 `app-<code>` 页面（`appView` 无 `props.ui`）行为不变；提供编辑器内升级动作，不做自动数据迁移。
- 后台 iframe 预览、`live` 相关逻辑、`VITE_WAP_BASE_URL` 的 iframe 用途一并移除；站点/uni 的 `embed=1` 模式可保留（无引用）或后续清理。

## 实施阶段

1. **P1 schema 与应用默认 UI**：`web/packages/page-schema/src/{types,appMaterials}.ts`、`defaultAppPageBlocks`；`web/packages/plugin-contract/src/types.ts`（manifest.ui 透传）；补 `BUILTIN_APP_UI` 单测。
2. **P2 PC 站点**：新增 `AppUIView.vue`，改造 `BlockRenderer.vue` 的 appView/composer 分支，`AppMaterialView` 挂载 composer 能力。
3. **P3 后台画布与检查器**：`@cs/ui` 新增 `AppUIRenderer.vue`/`AppComposerShell.vue`；改造 `AppBlockPreview.vue`、`BlockPreview.vue`、`editor.vue`（检查器「应用界面」面板 + 恢复默认 + 升级动作，删除 iframe/live）。
4. **P4 WAP**：`pages/apps/detail.uvue` 按 `ui.blocks` 渲染，`cs-page-renderer.uvue` 新增 works/composer 占位。
5. **P5 验证与清理**：移除无用 iframe 代码与配置，回归历史页面。

## 验证

- 类型检查：`pnpm --filter @cs/site typecheck`、`pnpm --filter @cs/admin typecheck`、`pnpm --filter @cs/platform typecheck`；`pnpm typecheck`。
- 单元测试：`pnpm test`（page-schema 默认 UI JSON、解析优先级）。
- Uni 编译：HBuilderX H5 编译（项目内现有编译脚本），确保 0 failed。
- 浏览器验证：
  - 后台打开应用装修页（如语音工坊）：断网/停用应用时画布仍完整渲染 UI JSON；检查器可增删/排序区块并即时反映画布。
  - 用户端 `/app/voice-studio`：区块顺序、样式与后台一致，composer 可正常合成，chips 填入输入框，works 弹窗播放。
  - WAP `#/pages/apps/detail?code=voice-studio`：同一 JSON 顺序渲染，composer 可交互。
  - 新建一个未安装应用并仅提供 manifest.ui：后台可预览、可装修，站点/ WAP 能渲染其 JSON（无交互组件时 composer 降级为占位）。

## 风险

- composer 的能力差异（对话流式、生图/视频任务、音乐、配音）由各端现有应用视图承担，JSON 只描述外壳与参数，避免重写业务逻辑；未知应用无对应视图时降级占位。
- uni-app 无法复用 `@cs/ui`/page-schema，需要在 `.uvue` 内做轻量 JSON 解析，字段增减需三端同步维护。
- 后台不得调用 client 接口（admin token 会 403），因此 `AppUIRenderer` 必须零请求，works 用占位。
- 旧页面与新 JSON 模式并存期间，旧页面仍可能与用户端存在差异；通过编辑器「升级」动作收敛，不做隐式迁移。
