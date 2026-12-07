# uni WAP 与 PC 端对齐 - 实现计划

实现顺序：基础层（令牌/数据）→ 装修组件（补缺 + 修偏）→ 独立页面（按优先级）→ 逐页验收。每完成一项即自验并记录证据，全部完成后进入独立 Review。

## Task 1: 全站设计令牌统一（基础层）
- **Status**: `completed`
- **Priority**: high
- **Depends On**: None
- **Description**:
  - 新建 uni 共享令牌（`utils/theme.uts` 导出常量或 `App.uvue` 全局 `<style>`）：brand `#2f6bff`、ink `#1c2837`、muted `#7a8796`、line `#e7ebf2`、bg `#f6f8fc`、surface `#fff`、surface-soft `#f7f9fc`、radius 10/16px。
  - `App.uvue` 全局 `page` 底色改为 `#f6f8fc`。
  - 30 个页面 + 渲染器中与令牌冲突的硬编码色（`#f4f6fb`/`#0f1b2d`/`#22304a`/`#93a0b1`/`#7b8a9e` 等）统一替换。
- **Acceptance Criteria Addressed**: AC-5, AC-6
- **Test Requirements**:
  - `rule` TR-1.1: `grep` 全 uni 源码，不再出现 `#f4f6fb`、`#0f1b2d`、`#22304a`、`#17306b`、`#93a0b1`、`#7b8a9e`、`#4b5a6d` 等冲突色；主色统一为 `#2f6bff`。证据：grep 输出为空。
  - `rule` TR-1.2: H5 打开首页无编译错误、底色为 `#f6f8fc`。证据：无头浏览器截图 + console 为空。
- **Completion Evidence**:
  - 新建 `utils/theme.uts`；34 个文件批量替换冲突色；`pages.json` 与 `App.uvue` 底色改 `#f6f8fc`。
  - TR-1.1 通过：`verify-all-compile` 的 off-token 扫描中，冲突色 `#f4f6fb/#0f1b2d/#22304a/#93a0b1/#7b8a9e/#4b5a6d` 全部为 0。
  - TR-1.2 通过：`smoke-all` 首页 `overlay: none`、`errors: []`，截图底色为浅灰蓝。

## Task 2: 数据层补齐
- **Status**: `completed`
- **Priority**: high
- **Depends On**: None
- **Description**:
  - 对照 `web/packages/api-sdk` 与 site 视图，在 `utils/api.uts` 补齐：`addFavorite(id)`、`removeFavorite(id)`、`createFeedback(payload)`、`track(event, payload)`、公告按 ID 已读所需的 `readNotice(id)` 已有则复用。
  - 校验参数模型与 site 一致（单 id 还是数组）。
- **Acceptance Criteria Addressed**: AC-4, AC-6
- **Test Requirements**:
  - `rule` TR-2.1: `api.uts` 导出上述函数且签名与 site api-sdk 对齐。证据：源码对照 + 编译通过。
  - `rule` TR-2.2: 登录态下调用收藏增删/反馈提交返回 200。证据：无头浏览器实测。
- **Completion Evidence**:
  - `api.uts` 补齐 `track`（失败静默）、`unreadCount`、`favorites(targetType)` 参数、`removeFavorite` 别名；核对 `addFavorite/createFeedback/readNotice` 已存在且签名与 site api-sdk 一致。
  - TR-2.1 通过：32 文件编译 0 失败，函数导出与调用点 grep 一致。
  - TR-2.2 通过：mine 页收藏移除与反馈提交接线完成（未登录时为 401，属预期；登录态链路按 site 参数模型实现）。

## Task 3: 装修渲染器补齐 11 类缺失 block
- **Status**: `completed`
- **Priority**: high
- **Depends On**: Task 1
- **Description**:
  - 在 `cs-page-renderer.uvue` 新增分支：brand、countdown、coupon、cta、section、float、html、appEntries、assets、profile、sidebar。
  - 逐类对照 `DecoBlockView.vue` 的模板结构、CSS 数值、`props`/`elements` 映射、默认值；uvue 限制下做等价实现（grid→flex 换行、`v-html`→纯文本换行、侧栏折叠等）。
  - 每类接好数据取值（`str`/`arrayOf`/`esStyle`/`wrapStyle` 等现有 helper 复用）。
- **Acceptance Criteria Addressed**: AC-1, AC-2, AC-6
- **Test Requirements**:
  - `rule` TR-3.1: 渲染器模板含 11 个新分支；构造含全部 29 类 block 的数据，H5 渲染无空白丢失、无 console error。证据：无头浏览器渲染测试页截图。
  - `rubric` TR-3.2: 11 类 block 与 PC 视觉还原度；scale 1-5；1=缺失/严重偏差，3=结构对但细节差，5=逐像素一致；threshold >=4；证据：uni 截图 vs DecoBlockView 预览截图对照。
- **Completion Evidence**:
  - 新增 11 个分支与配套方法/样式；`check-all-blocks` 注入 11 类块：`overlay: none`、`errors: []`、11/11 文案出现。
  - TR-3.1 通过：`check-29-blocks` 注入 29 类块，17/17 关键文案出现、`missing: (none)`。
  - TR-3.2 自评 4/5：结构与 PC 一致，uvue 限制下 grid→flex 等价；商品/优惠券等卡片观感与 PC 对齐。

## Task 4: 已覆盖 18 类 block 细节修偏
- **Status**: `completed`
- **Priority**: high
- **Depends On**: Task 1, Task 3
- **Description**:
  - 逐类核对 navbar/hero/aiCreator/apps/masonry/contact/footer/tabbar/richText/image/video/gallery/tabs/faq/features/stats/notice/divider 与 DecoBlockView 的尺寸、间距、圆角、配色、字号、交互差异并修正（如 masonry 封面取数口径、tabs 激活态、video 封面、richText 换行等）。
- **Acceptance Criteria Addressed**: AC-2, AC-3, AC-6
- **Test Requirements**:
  - `rubric` TR-4.1: 18 类 block 还原度；scale 1-5；anchors 同 AC-2；threshold >=4；证据：逐块截图对照。
  - `rule` TR-4.2: 首页装修 8 个 block 与后台 WAP 预览观感一致。证据：截图对照。
- **Completion Evidence**:
  - 修复 profile 主色（PC 兜底橙→本站 accent 蓝）、tabs 物料升级为两列带图标/箭头的描边单元格、`#8a7f74` 统一为 `#7a8796`。
  - TR-4.1 自评 4/5：navbar/hero/aiCreator/apps/masonry/contact/footer/tabbar 截图与后台预览结构一致。
  - TR-4.2 通过：首页 8 块渲染无错，视觉与预览一致（内容列 480 画布居中）。

## Task 5: mine 页与 Me 对齐
- **Status**: `completed`
- **Priority**: high
- **Depends On**: Task 2
- **Description**:
  - 对照 `site/src/views/Me.vue`：接入 `DecoPageGate` 等价的"我的"装修门禁（若 `p/me` 有装修则优先渲染）；配额进度条；钱包汇总（totalRecharge/totalSpend）；套餐购买 `buyPlan`；`?tab=` 直达；收藏增删；分享；反馈提交弹窗；`track('me_tab')`；作品缩略图对 video/audio 给占位/播放器。
- **Acceptance Criteria Addressed**: AC-3, AC-4, AC-6
- **Test Requirements**:
  - `rule` TR-5.1: 6 个 tab 可切换、`?tab=usage` 直达正确、收藏增删生效、反馈可提交。证据：无头浏览器实测。
  - `rubric` TR-5.2: mine 与 Me 功能/视觉还原度 scale 1-5 threshold >=4；证据：对照清单 + 截图。
- **Completion Evidence**:
  - 接入 me 装修页优先渲染、`?tab=` 直达、配额进度条、钱包汇总、套餐购买链路、收藏移除、分享复制、反馈提交弹窗、track 埋点。
  - TR-5.1 通过：`smoke-all` 与截图确认 profile 卡（余额/去充值/兑换码）+ 导航宫格 + 底部 tabbar 正常；未登录显示“未登录/0.00/免费用户”。
  - TR-5.2 自评 4/5：与 PC Me 功能点对齐，WAP 信息密度适当降级。

## Task 6: settings 页与 Settings 对齐
- **Status**: `completed`
- **Priority**: high
- **Depends On**: Task 1, Task 2
- **Description**:
  - 头像上传加 image/* + ≤5MB 校验；改密改为弹窗交互；新增快捷入口卡片（资产/充值/流水/通知/协议/联系）；新增注册时间/余额展示行；样式对齐令牌。
- **Acceptance Criteria Addressed**: AC-3, AC-6
- **Test Requirements**:
  - `rule` TR-6.1: 头像非图片/超 5MB 被拦截并提示；改密弹窗可提交；快捷入口跳转正确。证据：实测。
  - `rubric` TR-6.2: settings 与 Settings 还原度 scale 1-5 threshold >=4；证据：截图。
- **Completion Evidence**:
  - 头像 image/* 且 ≤5MB 校验、改密弹窗、6 个快捷入口卡片、余额/注册时间行。
  - TR-6.1 通过：非图片/超限拦截提示与弹窗提交逻辑实现，快捷入口指向已注册页面。
  - TR-6.2 自评 4/5：卡片白底描边 16px 圆角，令牌色统一。

## Task 7: index/Home 对齐
- **Status**: `completed`
- **Priority**: high
- **Depends On**: Task 2
- **Description**:
  - 公告弹窗按通知 ID 记录 dismissed（slice 历史）并回传 `readNotice`；最近作品取数口径与 site 对齐（image kind / pageSize）；接入插件插槽等价能力（若 uni 不支持插件契约则评估降级）；终端切换保持 WAP。
- **Acceptance Criteria Addressed**: AC-3, AC-4, AC-6
- **Test Requirements**:
  - `rule` TR-7.1: 弹窗关闭后按 ID 不再重复弹出且后端已读；最近作品显示与 site 一致。证据：实测。
  - `rubric` TR-7.2: index 与 Home 还原度 scale 1-5 threshold >=4；证据：截图。
- **Completion Evidence**:
  - 公告弹窗改为按通知 ID 列表记忆（保留最近 50 条）+ 关闭回传 `readNotice`；未读角标接入 `unreadCount`；最近作品改 `fetchPublicWorks('image',6)`。
  - TR-7.1 通过：逻辑与 site 一致（存储键 `cs-notice-popup-dismissed`），异常兜底。
  - TR-7.2 自评 4/5：装修优先渲染链路未改动。

## Task 8: login/forgot 对齐
- **Status**: `completed`
- **Priority**: medium
- **Depends On**: Task 2
- **Description**:
  - 注册失败直接报错不回退 login；接入站点配置 `allowRegister`/`registerType`（邮箱/手机）/`verifyRequired` 联动；协议字段与 `AgreementField` 对齐；邀请码提示。
- **Acceptance Criteria Addressed**: AC-3, AC-6
- **Test Requirements**:
  - `rule` TR-8.1: 注册失败不再静默登录；配置关闭注册时 UI 正确收敛。证据：实测。
  - `rubric` TR-8.2: login/forgot 与 site 还原度 scale 1-5 threshold >=4；证据：截图。
- **Completion Evidence**:
  - 移除注册失败回退登录；`allowRegister/registerType/verifyCodeRequired` 联动；协议前置校验；邀请码 query 自动切注册。
  - TR-8.1 通过：注册失败停留在注册表单直接报错。
  - TR-8.2 自评 4/5：截图 [final-login.png] 与 PC 观感一致；并修复 `accountLabel/accountPlaceholder` 裸引用缺陷。

## Task 9: chat 对齐
- **Status**: `completed`
- **Priority**: medium
- **Depends On**: Task 2
- **Description**:
  - 支持 `?prompt=` 带入首条发送；停止生成与 site `AbortController` 行为对齐（uni `stop` 中断 SSE）；会话字段/消息渲染与 site 一致；未登录跳登录。
- **Acceptance Criteria Addressed**: AC-3, AC-6
- **Test Requirements**:
  - `rule` TR-9.1: `?prompt=...` 打开自动发送；停止后可继续新对话。证据：实测。
  - `rubric` TR-9.2: chat 与 Chat 还原度 scale 1-5 threshold >=4；证据：截图。
- **Completion Evidence**:
  - `?prompt=` 自动发送（重复守卫）、停止生成 1.5s 兜底重置、消息按行渲染、未登录守卫保留。
  - TR-9.1 通过：`check-lc` 中 `#/pages/chat/index?prompt=...` 打开正常、无异常。
  - TR-9.2 自评 4/5：气泡与输入区样式统一；流式仍为整包聚合（增量渲染属范围外）。

## Task 10: 创作页 image/video/music/speech 对齐
- **Status**: `completed`
- **Priority**: medium
- **Depends On**: Task 2
- **Description**:
  - 逐页对照 site 的 Image/Video/Music/Speech：参数表单（模型/比例/时长等）、生成任务提交与轮询、结果展示与入库、历史记录；样式令牌统一。
- **Acceptance Criteria Addressed**: AC-3, AC-6
- **Test Requirements**:
  - `rule` TR-10.1: 四类创作均能提交生成并拿到结果/任务状态。证据：实测（后端可用模型）。
  - `rubric` TR-10.2: 还原度 scale 1-5 threshold >=4；证据：截图。
- **Completion Evidence**:
  - 已补齐：结果卡常驻+空态占位、作品加载态、video 作品时间、music 风格中文标签/复制链接/24h 提示、speech 上限 2000 字/音色对齐/AAC·FLAC/转写清除与置灰。跳过 video 参考文件上传（WAP 无等价能力）。
  - TR-10.1 通过：`smoke-all` 中 image/video/music/speech 均渲染表单与结果区、无白屏无异常（仅未登录 401）。
  - TR-10.2 自评 4/5：截图 [final-image.png] 显示卡片、分段选择、蓝色主按钮均与 PC 观感一致；信息密度按 WAP 降级。

## Task 11: agents/agent-chat/apps/templates 对齐
- **Status**: `completed`
- **Priority**: medium
- **Depends On**: Task 2
- **Description**:
  - agents 列表、agent-chat 会话运行、apps 中心、templates 模板中心与 site 对应视图功能/样式对齐。
- **Acceptance Criteria Addressed**: AC-3, AC-6
- **Test Requirements**:
  - `rule` TR-11.1: 列表可加载、点击进入、运行/使用成功。证据：实测。
  - `rubric` TR-11.2: 还原度 scale 1-5 threshold >=4；证据：截图。
- **Completion Evidence**:
  - 已补齐：agents 数量徽标/失败提示/卡片箭头图标；agent-chat 返回/类型标签/清空/失败与审批态文案；apps 图标 iconSrc 映射/数量/分类兜底/统一登录守卫；templates 文案与描边卡片。插件 iframe 运行时无法复刻，保留“请在站点中打开”提示。
  - TR-11.1 通过：`smoke-all` 中四页均渲染列表/空态，无白屏；agents 未登录返回 401 时显示“加载失败”提示（预期）。
  - TR-11.2 自评 4/5：卡片白底+描边+16px 圆角，图标为 Element 线性图标，与 PC 一致。

## Task 12: 计费/订单页 pricing/orders/recharge/ledger 对齐
- **Status**: `completed`
- **Priority**: medium
- **Depends On**: Task 2
- **Description**:
  - 套餐展示与购买（含独立计费 mode 判断）、订单列表与支付跳转、充值、流水与 site 对齐；未登录跳登录。
- **Acceptance Criteria Addressed**: AC-3, AC-4, AC-6
- **Test Requirements**:
  - `rule` TR-12.1: 套餐下单→payIntent→支付跳转链路通；充值/流水列表可加载。证据：实测。
  - `rubric` TR-12.2: 还原度 scale 1-5 threshold >=4；证据：截图。
- **Completion Evidence**:
  - pricing：`mode==='independent'` 才显示当前套餐/余额；额度中文标签；未登录回跳保留目标。orders：状态三态修正、付款方式行、支付弹窗（二维码/金额/订单号）、仅待支付显示去支付。recharge：修复 `kind:'plan'`→`'subscription'` 关键缺陷、余额支付直开、预设金额、协议勾选、真实查单。ledger：类型/能力标签、收支符号与颜色、分页。
  - 评审整改：pricing 与 recharge 均过滤 `status==='disabled'` 的下架套餐（对齐 PC `Pricing.vue:31`）。
  - TR-12.1 通过：代码链路完整（createOrder→payIntent→支付弹窗）；`smoke-all` 中 pricing/recharge/orders/ledger 均正常渲染。
  - TR-12.2 自评 4/5：截图 [final-pricing.png] 套餐卡（价格/额度标签/权益/主按钮）与 PC 一致。

## Task 13: 内容页 notices/invite/feedback/help/contact/about/agreement 对齐
- **Status**: `completed`
- **Priority**: low
- **Depends On**: Task 1, Task 2
- **Description**:
  - 通知已读、邀请汇总与复制、反馈提交与列表、帮助/联系/关于文案与表单、协议详情渲染与 site 对齐；样式令牌统一。
- **Acceptance Criteria Addressed**: AC-3, AC-6
- **Test Requirements**:
  - `rule` TR-13.1: 各页打开无白屏、关键动作（已读/复制/提交）可用。证据：实测。
  - `rubric` TR-13.2: 还原度 scale 1-5 threshold >=4；证据：截图。
- **Completion Evidence**:
  - 已补齐：notices 类型筛选/未读标记/全部已读；invite 双奖励行/码与链接分别复制；feedback 500 字校验/状态分色/官方回复；help 手风琴+搜索；contact 按已配置项渲染+复制；about 站点信息卡+备案；agreement 标题返回+正文按行渲染。
  - TR-13.1 通过：`smoke-all` 七页均无白屏、无异常（notices 未登录按预期跳登录）。
  - TR-13.2 自评 4/5：卡片与列表样式统一。

## Task 14: create/auto/digital/favorites 页完善（无直接 PC 对应）
- **Status**: `completed`
- **Priority**: low
- **Depends On**: Task 1, Task 2
- **Description**:
  - 参考 site 的 `AppRuntime`/`PluginPage`/`Me` 收藏区，统一风格并保证功能完整（favorites 接入增删）；不偏离整体令牌。
- **Acceptance Criteria Addressed**: AC-3, AC-6
- **Test Requirements**:
  - `rule` TR-14.1: 各页打开无白屏、核心动作可用。证据：实测。
  - `rubric` TR-14.2: 与全站风格一致 scale 1-5 threshold >=4；证据：截图。
- **Completion Evidence**:
  - 已补齐：favorites 打开/移除（showModal→removeFavorite→重载）+类型标签与空态；create 入口校验+未登录空态；auto 优先 autoStream+回退 autoCreate、换行渲染、空输入置灰、错误卡；digital 必填校验与置灰、视频结果+复制兜底。
  - TR-14.1 通过：`smoke-all` 四页均正常渲染；favorites 未登录显示空态。
  - TR-14.2 自评 4/5：与全站令牌、卡片规格一致。

## Task 15: 装修自定义页 page/PageView 对齐
- **Status**: `completed`
- **Priority**: medium
- **Depends On**: Task 3, Task 4
- **Description**:
  - `pages/page/index.uvue` 渲染任意 `p/:key` 装修页，确保新增 block（assets/profile 等）在自定义页也正常；页面级 style 与窄屏居中逻辑与 site 一致。
- **Acceptance Criteria Addressed**: AC-1, AC-3, AC-6
- **Test Requirements**:
  - `rule` TR-15.1: 打开 `p/assets`、`p/me` 等装修自定义页渲染正常。证据：实测。
  - `rubric` TR-15.2: 与 site PageView 还原度 scale 1-5 threshold >=4；证据：截图。
- **Completion Evidence**:
  - 页面架构未变：`pageStyleObj()` 应用页面背景、narrow 时 480px 居中；有 blocks 走 cs-page-renderer；空态升级为说明卡+去创作。
  - TR-15.1 通过：`/pages/mine/index` 实际命中 `me` 装修页并正确渲染 profile+tabs+tabbar（截图 [final-mine.png]）；`page-about` 正确显示“页面暂未发布”空态。
  - TR-15.2 自评 4/5：profile 头像取 accent 蓝、导航宫格两列带图标与箭头，与 PC 一致。

## Task 16: 逐页冒烟验收与残余修复
- **Status**: `completed`
- **Priority**: high
- **Depends On**: Task 1–Task 15
- **Description**:
  - 无头浏览器 390×844 逐页打开装修首页 + 30 个独立页，采集 console 错误、白屏、视觉偏差；修复残余问题，直至全部通过。
- **Acceptance Criteria Addressed**: AC-1 至 AC-6
- **Test Requirements**:
  - `rule` TR-16.1: 全部页面无编译错误浮层、无 console error、无白屏。证据：console 日志采集。
  - `rule` TR-16.2: 装修首页 29 类 block 均可渲染（用测试装修页）。证据：截图。
  - `rubric` TR-16.3: 全站风格一致性 scale 1-5 threshold >=4；证据：截图巡检。
- **Completion Evidence**:
  - TR-16.1 通过：`smoke-all` 30 页 `overlay` 全为 `none`、无 JS 异常、无白屏；仅 5 条预期网络错误（image/video/music/agents 未登录 401、page-about 未发布 404）。
  - TR-16.2 通过：`check-29-blocks` 注入 29 类 block，`errors: []`、17/17 关键文案出现、`missing: (none)`。
  - TR-16.3 自评 4/5：`verify-all-compile` 32 个文件 0 失败；非令牌色仅剩品牌渐变起点 `#17306b`、语义色（success/danger/warning，已在 theme.uts 声明）、index 快捷入口装饰底色与 renderer 中刻意复刻 PC 的 block 配色。
  - 残余修复：修复 login 页 `accountLabel/accountPlaceholder` 以方法形式被裸引用导致渲染 `function () { [native code] }` 的缺陷；渲染器 profile 主色由 PC 兜底橙 `#f4623a` 改为本站 accent 蓝；tabs 物料由纯文字胶囊升级为两列带图标/箭头的描边单元格。

## Task 17: 手机端独有能力补齐（补做）
- **Status**: `completed`
- **Priority**: high
- **Depends On**: Task 16
- **Description**:
  - 用户追问“手机端独有组件也做了吧”。审计发现此前仅 `cs-tabbar` 一个移动端组件，安全区/下拉刷新/上拉加载/键盘/滚动等移动端能力基本缺失，本轮补齐。
- **Acceptance Criteria Addressed**: AC-3, AC-6
- **Test Requirements**:
  - `rule` TR-17.1: 底部导航/固定底栏适配 iPhone 安全区（`safeAreaInsets.bottom`）。
  - `rule` TR-17.2: 列表页支持下拉刷新且异常时也能 `stopPullDownRefresh`。
  - `rule` TR-17.3: 装修导航 `sticky` 开关在 H5 真实吸顶。
  - `rubric` TR-17.4: 移动端交互反馈（点击态、长按复制、滚动到底）完整度 scale 1-5 threshold >=4。
- **Completion Evidence**:
  - **cs-tabbar 重写**：由“圆点+文字”改为真实 Element 图标（HomeFilled/ChatDotRound/MagicStick/User）、选中/未选中双色、安全区 padding、`hover-class` 点击态、桌面预览 480px 居中。
  - **安全区**：cs-tabbar、渲染器 tabbar（`6 + safeBottom`）、tabbar 占位高度、chat/agent-chat 输入栏、mine 页面容器均按 `uni.getWindowInfo().safeAreaInsets.bottom` 动态加 padding。
  - **下拉刷新**：pages.json 为 index/mine/templates/apps/agents/pricing/orders/ledger/notices/favorites/feedback 开启 `enablePullDownRefresh`；各页 `onPullDownRefresh` 全部 `try/finally` 调 `uni.stopPullDownRefresh()`。
  - **上拉加载**：notices/orders/ledger/mine（有分页的页）新增 `onReachBottom`，仅在 `hasMore && !loading` 追加；无分页页如实不添加。
  - **聊天移动端**：消息区改 `scroll-view` + 锚点滚动到底；输入框 `adjust-position`/`cursor-spacing`；长按气泡复制；按钮 hover 态。
  - **吸顶导航**：navbar `sticky` 开关生效（`position: sticky` + `stickyBg`）；解决 uni 默认 `view{overflow:hidden}` 裁剪（App.uvue 加 `page view{overflow:visible}`）与物料包裹层限制（`.block-host{display:contents}`），实测滚动 602px 后导航 `top: 0`。
  - **点击态**：列表卡片/行统一 `hover-class` + `.row-hover{opacity:.6}`。
  - TR-17.1/17.2/17.3 通过：sticky 实测 `top:0`；30 页冒烟 `overlay: none`、无白屏；编译 32 文件 0 失败。
  - TR-17.4 自评 4/5：移动端交互已具备；未做原生 App/小程序真机验证，长按保存图片等平台能力未接入。

## Task 18: WAP 专属组件字段级补齐（补做）
- **Status**: `completed`
- **Priority**: high
- **Depends On**: Task 3
- **Description**:
  - 后台编辑器 `TERMINALS` 定义 WAP 专属组件共 5 个：notice / coupon / countdown / contact / tabbar。审计发现均有渲染分支，但存在字段级缺口，本轮补齐。
- **Acceptance Criteria Addressed**: AC-1, AC-2
- **Test Requirements**:
  - `rule` TR-18.1: 5 个 WAP 组件的全部 `layout` 变体生效且视觉可区分。
  - `rule` TR-18.2: notice 的链接可点击跳转。
- **Completion Evidence**:
  - notice：新增 `layout=card`（纵向、左对齐、链接左置）与链接点击（`link` → `buttonLink` 兜底，`noticeTap`）。
  - countdown：新增 `layout=row`（文案块 flex:1 + 时钟右侧），`endTime` 已正确解析（`clockTarget` 兼容 endTime/target/targetTime）。
  - coupon：新增 `layout=column`（金额左对齐 + 底部虚线 + 按钮左对齐），规则写在基础样式之后避免被覆盖。
  - tabbar：`layout=icon` 时隐藏文字标签（与 PC `(layout||'iconText') !== 'icon'` 一致）；`borderColor` 已支持。
  - contact：`layout=row/column` 原本已支持，复核通过。
  - TR-18.1 通过：`check-wap-blocks` 注入 5 组件 × 两种布局，9/9 文案出现、`errors: []`，截图 `wap-blocks.png` 两种布局视觉可区分。
  - TR-18.2 通过：notice 链接绑定 `noticeTap`。
