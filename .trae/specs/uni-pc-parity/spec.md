# uni WAP 与 PC 端功能/风格对齐 - 产品需求文档

## Overview
- **Summary**: 让 uni-app WAP 端（`web/apps/uni`）在「装修组件渲染」与「独立页面功能/样式」两方面与 PC 站点前端（`web/apps/site` + `web/packages/ui` 的 `DecoBlockView`）达到 1:1 对齐。
- **Purpose**: 用户反馈 uni 端与后台装修预览/PC 前台在组件功能、页面完整度、配色风格上仍有大量差异；本次系统性收口差距，保证多端体验一致。
- **Target Users**: 通过 H5（`http://localhost:5173/h5/`）访问站点的 WAP 用户；后续可延伸到 App/小程序。

## Goals
- 装修物料渲染器覆盖 PC 端 `DecoBlockView` 全部 29 类 block，且每类的功能与视觉细节与 PC 一致。
- uni 端 30 个独立页面在功能点上对齐对应 site 视图，缺失能力补齐（数据层先到位再 UI）。
- 全站统一采用 site 的设计令牌（主色 `#2f6bff`、文字 `#1c2837`、次要 `#7a8796`、分割线 `#e7ebf2`、页面底色 `#f6f8fc`、卡片 `#ffffff`、圆角 10/16px），消除各自为政的硬编码色。

## Non-Goals
- 不在本轮新增后端接口；若 site 已有接口而 uni 未接，仅补齐前端调用。
- 不在本轮做原生 App / 小程序真机适配验收（H5 为验收端；代码不刻意破坏多端）。
- 不改租户后台 / 平台后台（`web/apps/admin`、`web/apps/platform`）。
- 不重写已与 PC 一致的渲染逻辑；只补差与修偏。

## Background & Context
- 现状（审计事实）：
  - `DecoBlockView.vue` 支持 29 类 block：navbar / hero / image / divider / richText / features / apps / gallery / tabs / faq / stats / brand / notice / countdown / coupon / cta / video / contact / section / tabbar / float / html / aiCreator / appEntries / masonry / assets / profile / sidebar / footer。
  - uni `cs-page-renderer.uvue` 仅覆盖 18 类，缺：brand、countdown、coupon、cta、section、float、html、appEntries、assets、profile、sidebar（共 11 类）；已覆盖块在样式数值/交互上仍与 PC 存在偏差。
  - site 设计令牌集中在 `web/apps/site/src/styles.css`；uni 端无 CSS 变量，各页面硬编码了不一致色值（页面底 `#f4f6fb`、文字 `#0f1b2d/#22304a`、次要 `#93a0b1/#7b8a9e` 等）。
  - 已审 5 组页面的具体缺口：
    - **mine vs Me**：缺 `DecoPageGate` 装修门禁、配额进度条、钱包汇总、套餐购买、`?tab=` 直达、收藏增删、分享、反馈提交弹窗、`track` 埋点。
    - **settings vs Settings**：缺头像上传类型/大小校验、快捷入口卡片、注册时间/余额行、改密用弹窗而非内联。
    - **index vs Home**：公告弹窗未按通知 ID 记录/回传已读、无插件插槽、无终端切换、最近作品取数口径不同。
    - **login vs Login**：注册失败不应回退再调 login、缺 `allowRegister`/`registerType`/`verifyRequired` 站点配置联动。
    - **chat vs Chat**：site 无删除会话按钮、支持 `?prompt=` 带入、`AbortController` 停止；uni 行为与字段需对齐。
  - 数据层 `web/apps/uni/utils/api.uts` 已覆盖大部分能力，但缺：`addFavorite`/`removeFavorite`、`createFeedback`（反馈提交）、`track` 埋点；`favorites()` 仅 GET。
- 约束：uvue 仅支持 flex（不支持 grid / column-count）、无 CSS 变量、无 HTML 富文本（`v-html` 不可用）；图标已在本轮改为 SVG Data URI（`utils/icons.uts`，293 个 Element 图标）。

## Functional Requirements
- **FR-1（组件覆盖）**: uni 渲染器必须支持 PC `DecoBlockView` 的全部 29 类 block；未支持的 block 不得静默丢失，需渲染或显式占位。
- **FR-2（组件功能细节）**: 每类 block 的可交互行为（tab 切换、倒计时、优惠券领取、CTA 跳转、悬浮按钮、侧边栏折叠、profile 头像/入口、assets 列表操作等）与 PC 一致。
- **FR-3（组件视觉细节）**: 每类 block 的尺寸、间距、圆角、配色、字号与 PC `DecoBlockView` 的 CSS/默认值一致（含 640px 响应式行为的 WAP 等价实现）。
- **FR-4（页面功能对齐）**: uni 的 30 个页面与 site 对应视图的功能点逐一对齐；site 有而 uni 缺的能力（见审计清单）补齐。
- **FR-5（数据层完备）**: 补齐 uni 缺失的前端 API 调用（收藏增删、反馈提交、埋点等），并保证参数模型与 site 一致。
- **FR-6（风格令牌统一）**: uni 全站颜色/圆角/字号统一到 site 令牌，消除不一致硬编码；通过共享常量集中管理。

## Non-Functional Requirements
- **NFR-1**: H5 端运行无编译错误、无控制台报错；`@vue/compiler-sfc` 模板编译通过。
- **NFR-2**: 头部无头浏览器 390×844 画布逐页冒烟通过：装修首页渲染所有 block 图标/图片正常；各独立页面可打开且无白屏。
- **NFR-3**: 不引入回归：已对齐的 navbar/hero/aiCreator/apps/masonry/contact/footer/tabbar 保持现状或更优。
- **NFR-4**: 改动分层可回退（先结构/数据，再样式，最后新能力），避免半成品态。

## Constraints
- **Technical**: uvue 限制（flex only、无 CSS 变量、无 `v-html`、无 grid）；多色图标走 SVG Data URI；H5 为唯一验收端。
- **Business**: 不新增后端接口；不改变站点既有数据契约。
- **Dependencies**: 依赖后端 8080 已运行且 CORS 放行（已完成）；HBuilderX H5 运行需重启以让 `/storage` 与 `/api` 代理生效（图片显示前置条件）。

## Assumptions
- "跟 PC 一样" 指：组件能力对齐 PC 装修编辑器 `DecoBlockView` 的全量 block；页面功能/风格对齐 site 前台视图，并在 WAP 画布内合理呈现（允许信息密度降级，但功能点不丢）。
- 本轮以 H5 验收为准，App/小程序端编译是否通过不在本轮硬性验收，但代码不主动破坏。

## Acceptance Criteria

### AC-1: 装修组件全覆盖
- **Type**: `rule`
- **Given**: 后台装修编辑器 `DecoBlockView` 支持的 29 类 block
- **When**: uni H5 加载包含任一类 block 的装修页
- **Then**: 该 block 被正确渲染（功能与视觉），不出现空白丢失
- **Pass Condition**: 29 类 block 均在 uni 渲染器中有对应分支且渲染成功
- **Evidence**: 无头浏览器渲染一个含全部 block 类型的测试装修页截图 + 渲染器源码分支清单

### AC-2: 已覆盖组件细节与 PC 一致
- **Type**: `rubric`
- **Dimension**: 已覆盖 18 类 block 与 PC 在尺寸/间距/配色/字号/交互上的还原度
- **Scale**: 1-5
- **Anchors**: 1 = 大面积偏差；3 = 主要结构对但细节（圆角/间距/字号）有明显差异；5 = 与 PC 预览逐像素一致
- **Pass Threshold**: >= 4
- **Evidence**: 同类 block 的 uni 截图 vs site/后台预览截图对照

### AC-3: 独立页面功能与 PC 对齐
- **Type**: `rubric`
- **Dimension**: uni 30 个页面相对 site 对应视图的功能完整度
- **Scale**: 1-5
- **Anchors**: 1 = 大量缺功能/占位；3 = 主要流程可用但缺若干入口；5 = 功能点逐一对应
- **Pass Threshold**: >= 4
- **Evidence**: 每页 uni vs site 功能点对照清单（tasks.md 中维护）

### AC-4: 数据层补齐
- **Type**: `rule`
- **Given**: site 已有的前端 API 能力（收藏增删、反馈提交、埋点等）
- **When**: uni 页面调用对应功能
- **Then**: 调用成功，参数模型与 site 一致
- **Pass Condition**: `api.uts` 补齐缺失函数且页面接线成功，无头浏览器实测通过
- **Evidence**: 接口 200 + 页面行为验证

### AC-5: 风格令牌统一
- **Type**: `rule`
- **Given**: site 设计令牌（brand/ink/muted/line/bg/surface/radius）
- **When**: 检查 uni 全站颜色与圆角
- **Then**: 不出现与令牌冲突的硬编码主色/文字色/页面底色；圆角统一
- **Pass Condition**: 共享令牌常量存在且 30 个页面 + 渲染器引用一致，grep 无冲突旧色值残留
- **Evidence**: 源码 grep 对比 + 截图观感

### AC-6: 无编译/运行错误
- **Type**: `rule`
- **Given**: uni H5 运行
- **When**: 打开装修首页与全部独立页面
- **Then**: 无 Vite 编译错误浮层、无 console error、无白屏
- **Pass Condition**: 无头浏览器逐页采集 console 均为空
- **Evidence**: 无头浏览器 console 日志采集

## Open Questions
- [ ] "跟 PC 一样" 是否包含 **site PC 宽屏布局**（多列/侧栏）在 WAP 的等价重排，还是仅对齐 **site WAP（terminal=wap）预览**？当前按"对齐 WAP 预览 + 补齐 PC 全量 block 能力"理解。
- [ ] 30 个页面中是否有本轮可降级（仅样式不动功能）的低优先级页？建议先做：mine/settings/index/login/chat + 组件缺失块，再做其余。
- [ ] 是否要求本轮顺带支持 App/小程序端编译通过，还是 H5 验收即可？
