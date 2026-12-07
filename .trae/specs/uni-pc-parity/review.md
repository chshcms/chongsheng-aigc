# uni WAP 与 PC 端对齐 - 独立评审记录

## Review Cycle 1（2026-11-29）

- **Reviewer**: 独立只读评审（全新上下文，read-only）
- **Scope**: spec.md 的 AC-1 ~ AC-6；tasks.md 的 Task 1–16
- **Result**: `fail`（4 项可执行缺陷）

### Checkpoints

| 检查点 | 结果 | 证据 |
|---|---|---|
| AC-1 装修组件全覆盖（29 类） | pass | 渲染器含 29 个 `n.type ===` 分支且与 `DecoBlockView` 完全对应；`check-29-blocks` 注入测试 `errors: []`、`missing: (none)` |
| AC-2 已覆盖块细节还原 | pass | hero/tabs/navbar/assets/notice 的内边距、圆角、描边与 PC 模板/CSS 一致；渲染器中 7/8 非令牌色可在 `DecoBlockView` 检索到，属刻意复刻 |
| AC-3 页面功能对齐 | pass（4/5，偏弱） | mine/settings/notices/pricing 结构对齐；但存在 2 处功能点缺失（见 Findings 3、4） |
| AC-4 数据层补齐 | fail | `addFavorite` 仅定义未接线（Findings 1） |
| AC-5 风格令牌统一 | pass | 冲突旧色 grep 为 0；剩余非令牌色均为装饰底色/PC 复刻色，无未声明的主色/文字色/页面底色 |
| AC-6 无编译/运行错误 | pass | `COMPILE: 32 files, 0 failed`；`smoke-all` 30 页 `overlay: none`、无白屏，仅 5 条预期 401/404 |

### Findings（评审缺陷）

1. `utils/api.uts` 的 `addFavorite` 全仓无调用点：收藏只有“移除”，缺“新增”入口，AC-4 未完整达成。
2. `tasks.md` Task 12 仍为 `pending` 且无 Completion Evidence，与“全部完成”不符（代码已具备）。
3. `pages/pricing/index.uvue`、`pages/recharge/index.uvue` 未过滤 `status === 'disabled'` 的下架套餐；PC `Pricing.vue:31` 明确过滤，导致 WAP 可展示/下单已下架套餐。
4. `pages/mine/index.uvue`：作品 Tab 缺 kind 筛选（全部/图片/视频/语音/音乐）；收藏 Tab 缺“打开”动作。

### 咨询性意见（不阻塞）

- `utils/theme.uts` 已声明令牌但无页面 import；取值一致，作为令牌单一事实来源的文档存在。

---

## 整改记录（Review Cycle 1 → 2）

| Finding | 处理 | 位置 |
|---|---|---|
| 1 | 作品 Tab 新增“收藏”按钮，调用 `addFavorite({targetType:'asset', targetId, title, meta})`，与 PC `favoriteAsset` 一致；收藏后若在收藏 Tab 则刷新 | `pages/mine/index.uvue` |
| 2 | Task 12 标记 `completed` 并补 Completion Evidence（含本次过滤整改） | `tasks.md` |
| 3 | pricing `buildPlans()`、recharge 套餐加载均过滤 `status === 'disabled'` | `pages/pricing/index.uvue`、`pages/recharge/index.uvue` |
| 4 | 作品 Tab 新增 kind 筛选（`workKind` + `changeWorkKind`，请求带 kind 参数）；收藏行新增“打开”（图片预览/其余复制链接） | `pages/mine/index.uvue` |
| 咨询性 | 保留 `theme.uts` 作为令牌单一事实来源的文档；样式表仍用字面值（uvue 无 CSS 变量） | — |

**整改自验**：
- `verify-all-compile` → `COMPILE: 32 files, 0 failed`
- `#/pages/mine/index` 冒烟 → `overlay: none`、`errors: 0`

---

## Review Cycle 2（2026-11-29）

- **Reviewer**: 独立只读评审（全新上下文）
- **Scope**: Review Cycle 1 的 4 项缺陷整改 + 总体门禁
- **Result**: `pass`

| 检查点 | 结果 | 证据 |
|---|---|---|
| FIX-1 收藏新增接线 | pass | `pages/mine/index.uvue:91` 作品卡「收藏」→ `favoriteWork`(798-811) 调 `addFavorite({targetType:'asset',targetId,title,meta})`；第 288 行导入 |
| FIX-2 Task 12 记录 | pass | `tasks.md:176` Status `completed`，185 行起 Completion Evidence |
| FIX-3 下架套餐过滤 | pass | `pricing/index.uvue:135`、`recharge/index.uvue:254` 均在映射前过滤 `disabled` |
| FIX-4 作品筛选 + 收藏打开 | pass | 第 79-83 行 kind-filter（全部/图片/视频/语音/音乐），`fetchAssets(page,pageSize,workKind)`(614)；收藏行「打开」`openFavorite`(135) |
| 门禁：编译 | pass | `COMPILE: 32 files, 0 failed` |
| 门禁：30 页冒烟 | pass | `TOTAL 30 BAD 5`，5 项均为预期 401/404，`blank:false`，无白屏 |
| 门禁：29 类 block | pass | `errors: []`、`present 17/17`、`missing: (none)` |

**FINDINGS**: none

**结论**：Review Cycle 2 通过，全部 AC 均有独立证据，无遗留可执行缺陷。


---

## Review Cycle 3（2026-11-29）— 手机端独有能力补齐

- **触发**: 用户追问「手机端独有组件也做了吧」，审计确认此前仅 `cs-tabbar` 一个移动端组件，安全区/下拉刷新/上拉加载/吸顶导航缺失。
- **实现自验**:
  - `COMPILE: 32 files, 0 failed`
  - `smoke-all` → `TOTAL 30 BAD 5`，5 项均为预期 401/404，`overlay: none`、无白屏
  - `check-29-blocks` → `errors: []`、`missing: (none)`
  - 吸顶实测（注入 `sticky: true` 的 navbar）：滚动 `scrollY=602` 后 `top: 0`、`position: sticky`
- **说明**: 本轮为新增能力，未改变既有 AC 判定；AC-1/AC-2/AC-3/AC-5/AC-6 仍成立。移动端交互见 tasks.md Task 17 的 Completion Evidence。
- **已知边界（诚实记录）**:
  1. 所有验证均在 H5（`http://localhost:5173/h5/`）；App/小程序端未真机验证。
  2. 原生能力类交互（长按保存图片、系统分享、扫码）未接入。
  3. 页面同时存在原生导航栏标题与页内大标题，属 iOS large-title 风格，为刻意保留。
