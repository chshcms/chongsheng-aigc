# 短漫剧应用 · 功能逻辑开发文档（已确认 · 参考生视频 + 演员库版）

> 状态：草案，确认后再开发。
> 本版要点：① 参考驱动直接生视频（角色参考 + 场景参考 + 音色参考，支持真人写实与动漫漫剧；真人对白同样用参考音色音频与视频一起生成）；② 租户后台内置默认「演员库」（按时代/地区/年龄/性别等筛选，可增删改）；③ 用户端流程：上传/AI 写剧本 → 分集与资产识别 → 建立资产（角色/场景/道具；形象支持生成/上传/从资产选择；音色支持上传/AI 设计）→ 分镜生成（脚本必须完整分析环境音、音效、视觉特效、BGM）→ 视频片段生成 → 视频合成。

## 1. 应用基本信息

| 项 | 值 |
| --- | --- |
| code | `short-comic-drama` |
| 显示名 | 短漫剧 |
| 图标 | `Film`（Element Plus） |
| 分类 | 创作 |
| 版本 | `1.0.0`（初版固定） |
| runtime | `process`（Go 子进程 + 前端 ESM 模块） |
| command | `./short-comic-drama` |
| 一句话简介 | 上传或 AI 编写剧本，自动分集与识别角色/场景资产，基于角色、场景、音色参考逐镜生成真人短剧或漫剧视频并合成成片 |
| 终端 | H5 / WAP：`native`；小程序 / APP：`webview`，url `/short-comic-drama` |
| 站点菜单 | 短漫剧（key: `drama`，path: `/short-comic-drama`） |
| 租户后台管理菜单 | 仅演员库（key: `actors`，admin；支持新增、编辑、删除） |

## 2. 产品定位与内容形态

### 2.1 定位

面向内容创作者与短剧团队的「AI 参考生视频短剧工作台」：

- 用户上传已有剧本（或粘贴文本）或让 AI 写剧本；
- AI 自动**分集**、**识别资产**（角色、场景、道具、音色建议），与「我的资产」及租户默认演员库匹配；
- 用户在「建立资产」阶段确认/补充角色（形象、音色）、场景（主图+多视图）、道具图片；
- AI 按集生成分镜，用户编辑确认；
- 每镜直接调用**视频生成模型**，携带角色参考图、场景参考图、台词参考音频与运镜/画面描述，**直接生成视频片段**（支持真人写实、国漫、日漫、韩漫、3D 等）；
- 真人写实对白与动漫对白统一走同一链路：**把角色参考音色合成的台词音频与角色/场景/道具参考图一起传入视频模型，直接生成带口型的对白视频片段**（不单独走数字人能力）；
- 后端用 ffmpeg 将各镜视频片段拼接、混音、烧录字幕，输出分集成片（可选合并全集）。

### 2.2 内容形态

| 形态 | 说明 | 实现方式 |
| --- | --- | --- |
| 真人短剧（真人漫剧） | 写实真人角色与实拍感场景 | 画风「真人写实」；角色参考可用真实人像或 AI 写实定妆照；对白镜将参考音色合成的台词音频与参考图一起传给视频模型，直接生成带口型的对白片段 |
| 动漫短漫剧 | 国漫 / 日漫 / 韩漫 / 3D 卡通 / 水墨 | 对应画风的角色三视图/立绘 + 场景概念图，走参考生视频 |
| 混合题材 | 同一部剧可混用不同角色/场景参考来源（默认演员库、我的资产、生成/上传） | 统一走参考生视频与拼接 |

明确不做：不以「静态图片 + 平移缩放 + 音频」为主成片方式；静态图仅作视频失败后的可选降级占位，并在成片标记降级镜号。

## 3. 用户角色与权限

| 角色 | 权限范围 |
| --- | --- |
| 站点 C 端用户 | 创建/编辑/删除自己的短漫剧项目；读取租户启用的默认演员库；管理自己的资产库（我的资产：角色/场景/道具）；管理项目角色、场景、道具、分集、分镜、配音与成片；调用 AI 生成；查看自己的作品 |
| 租户普通成员 | 同 C 端用户（无后台管理权限） |
| 租户管理员（`UserType` = `member` / `platform_user`） | 额外拥有「演员库」：维护租户默认演员库（筛选、新增、编辑、删除）；不提供模板管理与创作记录后台 |

隔离规则：用户侧业务查询使用 `sdk.OwnerScope`，管理员全租户查询使用 `sdk.Scope`；写操作必须叠加租户 ID 与归属校验。默认演员库是租户级共享数据，站点用户只读启用项，管理员可增删改；「我的资产」是用户级私有数据，按 `tenant_id + owner_id` 隔离，可跨项目复用。

## 4. 核心业务流程

### 4.1 主流程（六步）

```text
① 剧本输入
   ├─ AI 写剧本：灵感/梗概 + 题材/画风/集数等设定 → 编剧模型生成分集剧本
   └─ 上传/粘贴剧本：user 上传 .txt / .md 或粘贴正文 → 清洗分段
            │
            ▼
② 分集并识别资产
   ├─ AI 拆集：episodes[]（每集标题、梗概、剧情要点/剧本正文）
   └─ AI 识别资产：characters[]（姓名/别名/性别/年龄/时代/地区/身份/性格/外观/服饰/音色建议）
                    scenes[]（场景名/描述/氛围）
                    props[]（道具名/描述）
      与「我的资产」及租户默认演员库比对 → 标注「已匹配可复用 / 需新建」
            │
            ▼
③ 建立资产（项目资产列表：角色 / 场景 / 道具）
   ├─ 角色：名字（可改）、简介；形象可 AI 生成 / 上传 / 从资产选择（我的资产 + 默认演员库，支持时代/地区/年龄/性别筛选）；
   │        音色可上传样音（直接作为参考音频，不克隆）/ AI 设计（直接生成音色样音）/ 从内置音色选择 + 试听
   ├─ 场景：名字、简介/氛围；主图 + 多视图；图片可从资产选择 / AI 生成 / 上传
   ├─ 道具：名字、简介；图片可从资产选择 / AI 生成 / 上传
   └─ 项目资产可「保存到我的资产」，供后续项目复用
            │
            ▼
④ 分镜生成（按集，脚本分析必须完整）
   AI 将每集剧情拆成分镜：景别/运镜/时长/动作/画面描述/台词/说话人/情绪/字幕/转场
   + 环境音（ambient）+ 音效列表（sfx：名称/描述/时间点/时长/音量）
   + 视觉特效（vfx：慢动作/光效/粒子/镜头震动等）+ BGM 提示（情绪/风格/节奏/强度/音量/起止）
   → 用户编辑、增删、排序、单镜重写；缺失项校验并补齐
            │
            ▼
⑤ 视频片段生成（按镜，真人/动漫统一）
   先按角色参考音色合成每镜台词配音 → 再逐镜调 videos/generations 直接生成视频：
   refImages = 出场角色参考图 + 场景参考图 + 地道具参考图
   refAudios = 该镜台词音频（由角色参考音色合成，用于音色参考与口型同步）+ refAudioDurations
   prompt = 景别/运镜/动作/画面描述 + 环境音/音效文字描述 + 视觉特效/BGM 氛围/转场；size/duration 按画幅与模型参数
   → 真人写实对白镜同样用该链路直接生成带口型的对白片段
   支持单镜重生成、候选版本切换、失败重试
            │
            ▼
⑥ 视频合成
   ffmpeg：统一分辨率/帧率 → 按分镜顺序拼接 → 音轨策略（TTS / 视频原声 / 混合）→ BGM → 字幕 → 封面
   默认按集合成；可选「合并全集合成」输出整剧合集
            │
            ▼
[预览 / 查看详情 / 我的作品]
```

### 4.2 分集与状态模型

- **项目（Drama）** = 一部短剧，包含 1~N 集（`episode`）、项目级资产（角色/场景/道具）、模型与全局设置；
- **集（Episode）** = 独立拥有分镜（`shot`）、分镜视频、配音、成片地址、状态与进度；
- **项目状态**：`draft` 草稿 / `scripting` 剧本与拆集生成中 / `assets_ready` 资产已建立 / `storyboard_ready` 分镜就绪 / `generating` 素材与视频生成中 / `composing` 合成中 / `succeeded` 至少有一集成片 / `failed` 整体失败；
- **集状态**：`pending` 待生成分镜 / `storyboard_ready` 分镜就绪 / `generating` 视频生成中 / `composing` 合成中 / `succeeded` 已完成 / `failed` 失败；
- **资产/镜头素材状态**：角色参考图、场景参考图、镜头配音、镜头视频各自维护 `pending / running / succeeded / failed / skipped`，互不阻断。

## 5. 功能模块详述

### 5.1 站点创作台结构

顶部：标题 + 「创作台 / 我的作品」切换；未登录展示说明 + 登录按钮（统一 `requestLogin()`）；桌面端左右布局，移动端单列堆叠 + 底部固定操作条。

创作台按六步引导（顶部步骤条，可回退修改；已落库数据刷新/从 `?id=&episode=` 可恢复）：

#### 步骤一：剧本输入与设定

两种方式切换：

| 方式 | 说明 |
| --- | --- |
| AI 写剧本 | 多行输入故事灵感/梗概（3~2000 字，必填），可选内置题材（静态选项，自动带出画风与提示词补充） |
| 上传/粘贴剧本 | 上传 `.txt` / `.md` 文件（≤200KB，读取纯文本）或直接粘贴剧本正文（3~50000 字）；支持简单清洗（去空行、章节标题识别） |

通用设定：

| 字段 | 说明 |
| --- | --- |
| 剧名 | 可留空由 AI 生成/从剧本提取 |
| 题材 | 内置静态选项（都市逆袭、古装甜宠、悬疑反转、玄幻修仙、校园青春等；不做后台模板库，仅用于拼装提示词补充） |
| 内容形态/画风 | **真人写实** / 国漫彩漫 / 日漫 / 韩漫 / 水墨国风 / 3D 卡通 |
| 对白语言 | 中文（默认）/ 英语 / 日语 / 韩语 / 粤语；剧本分析的台词、旁白、字幕统一使用该语言，并约束 TTS 音色语言匹配与视频对白生成 |
| 画面比例 | `9:16` 竖屏（默认）/ `16:9` 横屏；此处为默认值，步骤五「全局视频生成设置」可调整 |
| 清晰度 | `720p` / `1080p`（映射视频模型 size 参数）；步骤五可调整 |
| 集数 | 自动分集（按剧本结构）或指定集数 1~10（默认自动） |
| 单集目标时长 | 60s / 90s / 120s（默认 90s）或每集分镜数 6/8/10/12 |
| 单镜时长 | 取视频模型 paramDefs 档位（如 5s/10s），默认 5s |
| 生成方式 | 统一参考生视频（真人/动漫对白镜均携带参考音色音频直接生成口型视频） |
| 音轨策略 | 混合（默认：TTS 台词 + 保留视频原声中的环境音/音效）/ 仅 TTS 台词（丢弃视频原声）/ 仅视频原声（无原声时回退 TTS） |
| 字幕 | 开关（默认开） |
| BGM | 默认由音乐模型按分镜 BGM 提示生成纯音乐（按集生成，可重新生成）；也可上传本地音频；音量默认 0.15 |
| 全局参考素材 | 可选上传风格/人物/场景参考（最多 5 张，「选择参考」交互） |

模型选择（均调 `/api/v1/client/ai/catalog?capability=<capability>`，仅过滤禁用厂商 `enabled === false`，展示厂商 LOGO/模型名/输入输出价格，`default: true` 跨厂商稳定置顶并作为初始值，无可用模型展示空状态）：

| 角色 | capability | 必选 |
| --- | --- | --- |
| 编剧/拆集/分镜模型 | `chat` | 是 |
| 资产图片生成模型 | `image` | 是（可在步骤三「全局生成设置」中调整；也可全部手动上传参考图） |
| 镜头视频模型 | `video` | 是（可在步骤五「全局视频生成设置」中调整） |
| 配音模型 + 旁白音色 | `tts` | 是 |
| 音频生成模型 | `audio` | 否（AI 音色设计需要：根据音色描述直接生成样音与设计音色台词） |
| 音乐模型 | `music` | 否（生成整集 BGM；不选时可上传 BGM 或跳过） |

参数选项（时长、分辨率、音色等）从模型 `paramDefs` 动态生成；价格优先 `retailPrice`，为 0 回退 `suggestPrice`。

点击「开始解析」：进入 AI 处理（流式 loading + 真实/模拟进度），完成后进入步骤二。

#### 步骤二：分集与资产识别

AI 处理结果落库并在页面展示可审核、可编辑的识别结果：

**分集区**：
- 每集卡片：集号、标题、梗概、剧情要点（可编辑），支持新增集、删除集、编辑标题/梗概、上下移动；
- 选择要进入制作的集（默认全集，后续可按集制作）。

**识别资产区（角色 / 场景 / 道具）**：
- 角色列表：识别出的角色（姓名、别名、性别、年龄、时代、地区、身份、性格、外观、服饰、音色建议）；每项显示匹配状态：
  - 已在「我的资产」或默认演员库中匹配到：展示匹配项缩略图 + 来源标签（我的资产 / 默认演员库），可切换「复用该资产 / 新建自定义」；
  - 未匹配：默认「新建自定义」，提供「从演员库选择 / 从我的资产选择」入口。
- 场景列表：场景名、别名、描述、氛围；支持匹配「我的资产」中的场景或新建；
- 道具列表：道具名、别名、描述；支持匹配「我的资产」中的道具或新建；
- 用户可编辑资产名、别名、外观、时代、地区等识别结果，确认后点击「确认并建立资产」进入步骤三。

#### 步骤三：建立资产（角色 / 场景 / 道具）

顶部资产 TAB：「角色 / 场景 / 道具」，右侧显示「我的资产」入口与「旁白音色」配置（选择内置音色 + 试听 / 上传样音 / AI 设计直接生成样音）。

**全局生成设置**（步骤三顶部，作用于本项目全部资产图片的生成，修改后持久化到项目；仅影响后续生成，不覆盖已有图片）：
- **生成模型**：资产生成模型（catalog `image`，默认取步骤一选择，可切换/重选）；
- **风格**：跟随项目画风（默认）/ 真人写实 / 国漫彩漫 / 日漫 / 韩漫 / 水墨国风 / 3D 卡通；
- **角色版式**：单视图（1 张正面半身/全身定妆）/ 三视角（正面、45°侧面、正侧面共 3 张）/ 三视图（正面、侧面、背面共 3 张）/ 表情四宫格（1 张表情集，可选）；
- 角色版式决定角色形象生成的张数与提示词结构：多图版式逐张生成，后续张以首张正面图作为 `refImages` 保持人物一致性，首张设为主图；场景固定主图 + 多视图，道具默认单图（可追加多张）。

**资产列表通用规则**：
- 每个资产卡片支持：名称可修改、简介/描述可编辑、删除、新增；
- 所有图片槽位（角色形象、场景主图与多视图、道具图）统一提供三种来源：
  1. **生成**：调用「全局生成设置」里的生成模型、风格（角色追加角色版式）按描述生成（提交前点数预检）；
  2. **上传**：从本地选择图片（jpg/png/webp，≤10MB）；
  3. **从资产选择**：打开资产选择弹窗，来源包括：
     - 「我的资产」：当前用户已保存的角色/场景/道具资产及图片（按资产类型筛选）；
     - 「默认演员库」：租户后台维护的启用演员，支持按**时代、地区、年龄、性别**、关键词筛选，选中后复制演员信息与参考图快照到项目角色（不回写演员库）；
     - 场景/道具图片选择可从「我的资产」中的场景/道具图片及本项目已有图片中选择。
- 项目资产支持「保存到我的资产」，将当前名字、简介、图片与音色信息保存为用户级可复用资产。

**角色区**：
- 卡片字段：名字（可修改）、简介、时代、地区、性别、年龄、身份、外观/服饰描述、形象（主图 + 多张参考图缩略图，主图可标记）、音色；
- 形象操作：生成（按全局生成设置中的生成模型、风格与角色版式生成，如单视图/三视角/三视图；真人写实为真人定妆照）、上传、从资产选择（我的资产 / 默认演员库筛选）；可追加/替换参考图、设主图、删除图片；
- 音色操作（三选一）：
  - **选择**：从当前 TTS 模型内置音色中选择（名称/性别/年龄/适用场景/标签 + 试听）；
  - **上传**：上传样音（5~30 秒，≤10MB）→ 保存 `voice_sample_url`/`voice_sample_asset_id`/`voice_sample_duration` 与 `voice_source='upload'`，可试听；**不做任何克隆（不调用 `voice_clone`）**，该样音直接作为音色参考音频，在角色台词镜生成视频时随参考图一起提交给视频模型（写入 `refAudios`）；
  - **设计（AI 生成）**：根据角色名字、简介、年龄、性别、外观、对白语言生成音色描述（或用户自行填写，如「低沉沙哑的成熟男声，语速偏慢，带轻微东北口音」）+ 试听文本，调用 catalog `audio` 能力（`/api/v1/client/ai/audio/generations`，`text=试听文本`，`instruct=音色描述`）**直接生成音频样音**并试听；满意后保存 `voice_design_prompt`、`voice_sample_url`、`voice_source='design'`；后续角色台词使用该 `audio` 模型 + `instruct=voice_design_prompt` + `text=台词` 直接合成（计费按 `audio` 能力），用户也可切换为内置音色或其他方式。
- 批量操作：「一键生成缺失形象」（已有用户上传/已生成/已从资产选择的跳过；提交前点数预检）。

**场景区**：
- 卡片字段：名字（可修改）、简介/氛围描述、**主图 + 多视图**（多张参考图缩略图，主图可标记）；
- 图片操作：主图与多视图均可生成（空镜概念图）、上传、从资产选择（我的资产 / 本项目图片）；支持追加/删除视图、设主图；
- 批量操作：「一键生成缺失场景图」（提交前点数预检）。

**道具区**：
- 卡片字段：名字（可修改）、简介/描述、道具图片（可多张，主图标记）；
- 图片操作：生成（道具设定图，纯色/透明背景为佳）、上传、从资产选择（我的资产）；
- 批量操作：「一键生成缺失道具图」（提交前点数预检）。

确认资产齐备后进入步骤四。

#### 步骤四：分镜生成（按集）

按集 TAB 切换（每集独立分镜）；点击「生成分镜」：

- 将本集剧情 + 角色/场景/道具资产摘要 + 画风/比例/时长 + **对白语言**约束交给编剧模型，生成该集分镜 JSON（结构同 8.1，**台词/旁白/字幕使用项目对白语言；必须包含环境音、音效列表、视觉特效、BGM 提示与转场**）；
- 流式展示，解析失败自动重试一次，仍失败保留原文；
- 解析后做声音/特效字段完整性校验：缺失或空泛的字段自动触发一次「补全声音与特效设计」AI 调用补齐（仍缺失则填默认值并提示用户确认）；
- 成功后保存到该集分镜，用户可编辑。

分镜编辑（每集独立）：
- 每镜卡片除画面字段外，新增「声音与特效设计」区：
  - **视觉特效（vfx）**：慢动作/特写推镜/光效/粒子/镜头震动/转场效果等；
  - **环境音（ambient）**：文字描述（可编辑，随视频生成请求一起提交，不单独生成或上传音频文件）；
  - **音效列表（sfx）**：可增删编辑的文字条目 `{name, description, timeSec, durationSec, volume}`，随视频生成请求一起提交，不单独生成或上传音频文件；
  - **BGM 提示（bgm）**：情绪、风格、节奏、强度、音量、起止提示（按集合成整体 BGM 计划 `bgmPlan`）；
  - **视觉特效（vfx）**：慢动作/光效/粒子/镜头震动等；
  - **转场（transition）**：硬切/叠化/闪白/推拉等；
- 每镜卡片其余字段：镜号、视频缩略图/占位、场景选择、出场角色多选、出场道具多选、景别、运镜、时长、动作、画面描述、台词、说话人（角色/旁白/无）、情绪、字幕；降级占位镜头显示降级标记；
- 操作：上移/下移、删除、插入分镜、单镜重写文字（chat 仅重写该镜）、重新生成整集分镜（二次确认）；
- 批量操作：「一键生成本集配音」（若尚未配置音色则禁用并提示）、「生成/上传本集 BGM」（`music` 能力生成或上传，提交前点数预检）、「一键生成本集视频」、「合成成片」。

#### 步骤五：视频片段生成（按镜）

**全局视频生成设置**（步骤五顶部，作用于本项目全部镜头视频生成，修改后持久化到项目；仅影响后续生成，不覆盖已生成的镜头）：
- **生成模型**：catalog `video` 模型选择器（默认取步骤一选择，可切换）；
- **画面比例**：`9:16` / `16:9`（或模型 `paramDefs` 支持的其他比例）；
- **清晰度**：按模型 `paramDefs` 提供档位（如 480p / 720p / 1080p，默认 720p；无匹配档位时取最接近项并提示）；
- **时长档位**：按模型 `paramDefs`（如 5s / 10s，单镜可覆盖，默认取项目 `shot_duration`）；
- 以上设置会用于批量生成与单镜重新生成；切换比例/清晰度/模型后列表提示「重新生成生效」。

- **先配音**：点击生成视频前自动确保需要配音的镜头已有配音（缺失则提示先生成配音或自动先生成，自动生成需点数预检）；配音按角色音色来源处理并匹配项目对白语言：内置音色走 TTS、AI 设计走 `audio` 模型 + `instruct=voice_design_prompt` 直接合成、旁白用旁白音色；**上传样音角色不克隆、不强制生成 TTS 台词，直接将样音作为参考音频随视频提交**（台词文本写入 prompt）；`speaker === '无'` 或空台词跳过并标记 `skipped`；
- **环境音/音效不单独生成**：分镜中的环境音与音效仅作为文字描述随视频生成请求一起提交，由视频模型把环境音、音效、视觉特效与对白一起生成到视频片段中；BGM 仍按集单独生成/上传；
- **统一参考生视频（真人写实与动漫一致）**：所有镜头（含真人对白特写）都调用 `/api/v1/client/ai/videos/generations`：
  - `refImages`：按 8.2 规则组装出场角色参考图 + 场景参考图 + 出场道具图 + 全局参考/首帧；
  - `refAudios` + `refAudioDurations`：按角色音色来源组装——内置/AI 设计音色为台词配音音频 + 时长；上传样音角色为其样音文件 + 样音时长（作为音色参考，不克隆）；旁白为旁白配音；随视频一起提交得到带口型/对白的视频片段；
  - `prompt` 中同时写入环境音、音效列表（含时间点/时长/音量提示）、视觉特效、BGM 情绪与转场描述，随视频生成请求一起提交，由视频模型原生生成对应画面与环境声/音效；
  - `size`、`duration` 按模型参数映射；
  - 若视频模型不支持 `refAudios` 导致任务失败，自动去掉音频参考重试一次（`audio_ref_used=false`），改用 TTS 后期配音（前端提示该镜口型由视频原声改为后期配音）。
- **结果**：成功后保存 `video_url`、`video_cover_url`、`video_duration`，保留最近 3 个候选版本，用户可切换主用版本；失败显示错误并可单镜/批量重试；
- **批量**：视频并发 1~2，展示已完成/总数进度与模拟进度条；提交前按视频总秒数（或模型计价单位）调用 `checkPoints()` 预检，不足只弹窗不落库、不发起任务；
- 支持单镜修改 prompt / 参考图后重新生成；支持上传替换视频（可选，便于补齐镜头）。

#### 步骤六：视频合成与预览

- 合成前校验本集所有分镜均有主用视频或符合降级条件；缺失则列出镜号并高亮；同时校验本集 BGM（生成或上传）状态，缺失 BGM 时提示可选择「继续合成（无 BGM）」或返回生成/上传；
- 点击「合成成片」→ 调后端 `POST /episodes/:id/compose`（或项目合并合成）；后端 goroutine 执行 ffmpeg，按 9.2 处理台词/视频原声、BGM、转场与字幕，前端轮询项目/集详情的 status/progress 展示进度条（模拟进度上限 95%，完成替换为 100%）；
- 完成后展示播放器（MP4），支持「重新合成」「返回编辑」「查看成片详情」；
- **合集**：当项目多集均有成片时，提供「合并全集合成」按钮，后端按集顺序 concat 输出全集视频（可选）；
- 「查看成片详情」统一走 `ctx.openAssetDetail({ kind:'video', title, url, cover, mime:'video/mp4', prompt, createdAt, mine:true })`，不传 `id/taskId`（插件自产文件无宿主资产 ID），宿主无此能力才回退原文件；
- 视频卡片不内嵌 `<video controls>`：封面用 `cover_url` 或 `<video :src="url + '#t=0.1'" preload="metadata" muted playsinline>` 首帧，点击进入详情；卡片统一比例紧凑，移动端两列。

### 5.2 我的作品

- 卡片网格（宽屏 3 列 / 移动端 2 列），固定封面比例（`object-fit: cover`）；
- 信息：封面、剧名、题材/画风标签、集数、成片总时长、状态徽标、创建时间；
- 操作：继续编辑（进入对应项目/集）、预览分集列表、查看成片、删除（二次确认）；
- 生成中显示模拟进度条（先快后慢 `95 * (1 - Math.exp(-elapsed/20))`，封顶 95%，完成/失败替换，卸载清理定时器）；
- 只展示当前登录用户自己的作品；分页每页 12（加载更多），状态筛选 + 关键字搜索。

### 5.3 租户后台：演员库（`admin: true`，key=`actors`）

租户级默认演员库，站点用户可在建立角色时「从资产选择 → 默认演员库」筛选复用；管理员可增删改。

**筛选条件**（列表顶部，多条件组合 + 重置）：
- 时代：现代 / 民国 / 古装 / 年代 / 未来 / 通用；
- 地区：大陆 / 港台 / 日韩 / 欧美 / 东南亚 / 其他 / 通用；
- 年龄：18-25 / 26-35 / 36-50 / 50+ 或直接按年龄区间筛选；
- 性别：男 / 女 / 其他；
- 画风/类型：真人写实 / 动漫 / 通用；
- 启用状态：启用 / 停用 / 全部；
- 关键词（名称、简介、身份、标签）。

**列表**：参考图缩略图（主图）、名称、性别、年龄、时代、地区、类型（身份）、默认音色、启用状态、排序、来源（内置/自建）。

**新增/编辑演员**：
- 字段：名称、性别、年龄、时代、地区、适用画风（多选）、身份类型（霸总/女主/反派/配角/长辈/侦探/搭档等）、性格、简介、外观描述、服饰描述、默认音色（从 TTS 模型音色列表选择，带试听）、启用、排序；
- 参考图：上传（1~4 张，可设主图/删除）或「AI 生成定妆图」（按适用画风 + 外观描述调 image 模型；后台无点数概念，仍需管理员登录校验，若网关不可用则提示仅支持上传）；
- 删除（确认）、启用/禁用（禁用后站点默认演员库不可见，已被引用到项目的快照不受影响）；
- 每租户首次进入一次性初始化 10 个内置演员（seed 标记，删除后不恢复），覆盖多元时代/地区/年龄/性别，参考图初始为空，可 AI 生成或上传替换：
  1. 现代·大陆·青年·男（都市霸总）
  2. 现代·大陆·青年·女（清冷女主）
  3. 现代·大陆·中年·男（威严董事长/长辈）
  4. 现代·日韩·青年·女（甜系女主）
  5. 现代·欧美·青年·男（硬汉侦探）
  6. 古装·大陆·青年·男（少年将军）
  7. 古装·大陆·青年·女（古灵精怪郡主）
  8. 民国·大陆·青年·女（旗袍名媛）
  9. 民国·大陆·中年·男（商会大佬）
  10. 年代·大陆·老年·女（慈祥长辈）

> 站点用户的「我的资产」（角色/场景/道具）由用户自己在创作台保存与复用，不在租户后台展示。

### 5.4 多端与主题

- 站点桌面端双栏（左：资产/分镜编辑，右：预览/视频生成），移动端单列堆叠，底部操作条不溢出；
- 管理页在租户后台普通容器中渲染，`--site-*` 变量全部带兜底，不依赖宿主 UI 组件库；
- 仅使用 `--site-bg / --site-surface / --site-surface-soft / --site-ink / --site-muted / --site-line / --site-brand`（含兜底），亮色与暗夜黑均检查对比度；
- 全量中英双语，跟随 `cs-site-locale`（`@cs/ui/i18n` 响应式 `locale`），禁止只写死中文；
- 自定义下拉/浮层方向自适应（下方不足且上方更宽裕时向上展开，`max-height: 300px` + 内部滚动）。

## 6. 数据模型

表名前缀统一 `ext_short_comic_drama_`（`short-comic-drama` 下划线化）。

### 6.1 `ext_short_comic_drama_drama`（短剧项目主表）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(64) PK | `sdk.GenID()` |
| tenant_id / owner_id / owner_name | varchar | 租户与归属 |
| title | varchar(255) | 剧名 |
| synopsis | text | 故事灵感（AI 写剧本时） |
| script_source | varchar(16) | `ai` 或 `upload` |
| script_text | longtext | 原始剧本正文/粘贴文本 |
| logline | varchar(500) | 一句话卖点 |
| genre | varchar(64) | 题材 |
| art_style | varchar(32) | `realistic` / `guoman` / `anime` / `manhwa` / `ink` / `3d` |
| dialogue_language | varchar(16) | 对白语言：`zh` 中文 / `en` 英语 / `ja` 日语 / `ko` 韩语 / `yue` 粤语（约束剧本台词/旁白/字幕、TTS 音色与视频对白生成） |
| asset_style | varchar(32) | 资产全局生成风格：为空跟随 `art_style`，否则取 `realistic` / `guoman` / `anime` / `manhwa` / `ink` / `3d` |
| character_layout | varchar(24) | 角色版式：`single` 单视图 / `three_angle` 三视角 / `three_view` 三视图 / `expression_grid` 表情四宫格 |
| aspect_ratio | varchar(16) | 视频全局画面比例：`9:16` / `16:9`（默认取步骤一，步骤五可改） |
| resolution | varchar(16) | 视频全局清晰度：`480p` / `720p` / `1080p`（以视频模型 paramDefs 为准，步骤五可改） |
| episode_count | int | 集数 |
| episode_duration | int | 单集目标时长（秒） |
| shot_duration | int | 默认单镜时长 |
| audio_mode | varchar(16) | `mix` 混合（默认：TTS 台词 + 视频原声环境音/音效）/ `tts` 仅 TTS 台词 / `video` 仅视频原声 |
| subtitles | bool | 是否烧录字幕 |
| bgm_volume | float | BGM 默认混音音量（0~1，默认 0.15；BGM 素材按集存储在 episode） |
| ref_images | text(JSON) | 全局参考素材 |
| chat_provider/chat_model | varchar | 编剧/拆集/分镜模型 |
| image_provider/image_model | varchar | 资产全局生成模型（步骤三全局生成设置可改） |
| video_provider/video_model/video_duration | varchar/int | 视频全局生成模型与时长档位（步骤五全局视频生成设置可改） |
| tts_provider/tts_model/narrator_voice | varchar | 配音模型与旁白音色 |
| audio_provider/audio_model / music_provider/music_model | varchar | AI 音色设计（audio）、BGM 模型（均可空）；不使用音色克隆模型 |
| status / progress | varchar / int | 项目状态与合并进度 |
| cover_url | text | 封面（优先第一集成片封面） |
| collection_url | text | 合并全集视频（可选） |
| collection_duration | float | 合集时长 |
| error_msg | text | 错误信息 |
| created_at / updated_at | datetime | 时间戳 |

### 6.2 `ext_short_comic_drama_episode`（分集表）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(64) PK | |
| drama_id | varchar(64) index | 所属项目 |
| tenant_id / owner_id | varchar | 隔离字段 |
| idx | int | 集号（从 1 开始） |
| title | varchar(255) | 集标题 |
| summary | text | 集梗概 |
| outline | text | 剧情要点/本集剧本正文（AI 拆集或用户编辑） |
| status | varchar(24) | pending / storyboard_ready / generating / composing / succeeded / failed |
| progress | int | 0~100 合成/批量进度 |
| cover_url | text | 本集封面 |
| video_url | text | 本集成片地址 |
| video_duration | float | 本集时长 |
| error_msg | text | 错误信息 |
| bgm_plan | text | 本集 BGM 计划（由分镜 bgm 提示汇总：情绪曲线/风格/节奏/时长） |
| bgm_url | text | 本集 BGM 音频地址（音乐模型生成或上传） |
| bgm_status | varchar(16) | pending/running/succeeded/failed/skipped |
| bgm_asset_id | varchar(64) | BGM 资产 ID |
| bgm_error | text | BGM 错误信息 |
| created_at / updated_at | datetime | |

### 6.3 `ext_short_comic_drama_character`（项目角色表）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(64) PK | |
| drama_id | varchar(64) index | 所属项目 |
| tenant_id / owner_id | varchar | 隔离字段 |
| actor_id | varchar(64) | 来源默认演员库 ID（新建为空） |
| my_asset_id | varchar(64) | 来源「我的资产」ID（为空表示新建） |
| name | varchar(128) | 角色名（可修改，项目内唯一） |
| aliases | text(JSON) | 别名列表（资产识别合并用） |
| intro | text | 简介 |
| gender / age / era / region / role | varchar | 性别、年龄、时代、地区、身份 |
| personality | text | 性格 |
| appearance / costume | text | 外观、服饰 |
| voice / voice_name / voice_source | varchar | 音色 ID、显示名；`preset` 内置 / `upload` 上传样音（参考音频，不克隆）/ `design` AI 设计（直接生成音频）/ `none` |
| voice_design_prompt | text | AI 音色描述/指令（instruct，用于生成样音与后续台词合成） |
| voice_preview_text | varchar(255) | 音色设计试听文本（按对白语言默认示例） |
| voice_sample_url / voice_sample_asset_id / voice_sample_duration | text/varchar/float | 样音地址、资产 ID 与时长（上传样音或 AI 设计直接生成的音频；上传样音直接作为参考音频，不克隆） |
| voice_audio_provider / voice_audio_model | varchar | 设计音色所用 audio 模型快照（设计音色台词合成使用） |
| ref_images | text(JSON) | 角色形象参考图列表（主图 + 多视图，1~4 张） |
| main_image_url | text | 主图（用于缩略图与默认参考） |
| ref_status / ref_task_id / ref_asset_id / ref_prompt / ref_error | varchar/text | 图片生成状态与结果 |
| sort_order | int | 排序 |
| created_at / updated_at | datetime | |

### 6.4 `ext_short_comic_drama_scene`（项目场景表）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(64) PK | |
| drama_id / tenant_id / owner_id | varchar | 归属 |
| my_asset_id | varchar(64) | 来源「我的资产」ID（可空） |
| name | varchar(128) | 场景名（可修改，项目内唯一） |
| aliases | text(JSON) | 别名 |
| description / atmosphere | text | 描述、氛围 |
| main_image_url | text | 场景主图 |
| ref_images | text(JSON) | 多视图图片列表（主图 + 各视角） |
| ref_status / ref_task_id / ref_asset_id / ref_prompt / ref_error | varchar/text | 图片生成状态与结果 |
| sort_order | int | 排序 |
| created_at / updated_at | datetime | |

### 6.5 `ext_short_comic_drama_prop`（项目道具表）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(64) PK | |
| drama_id / tenant_id / owner_id | varchar | 归属 |
| my_asset_id | varchar(64) | 来源「我的资产」ID（可空） |
| name | varchar(128) | 道具名（项目内唯一） |
| aliases | text(JSON) | 别名 |
| description | text | 描述 |
| main_image_url | text | 道具主图 |
| ref_images | text(JSON) | 道具图片列表 |
| image_status / image_task_id / image_asset_id / image_prompt / image_error | varchar/text | 图片生成状态与结果 |
| sort_order | int | 排序 |
| created_at / updated_at | datetime | |

### 6.6 `ext_short_comic_drama_shot`（分镜表）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(64) PK | |
| drama_id / episode_id | varchar(64) index | 所属项目与分集 |
| tenant_id / owner_id | varchar | 隔离字段 |
| idx | int | 集内镜号（从 1 开始） |
| scene_id / scene_name | varchar | 场景引用与名称快照 |
| character_names | text(JSON) | 出场角色名列表 |
| prop_names | text(JSON) | 出场道具名列表 |
| shot_size / camera_move | varchar | 景别、运镜 |
| duration_sec | float | 单镜时长（秒） |
| action / visual_prompt | text | 动作表情、画面描述 |
| dialogue / speaker / subtitle | text/varchar | 台词、说话人、字幕 |
| emotion | varchar(64) | 情绪 |
| transition | varchar(32) | 转场：cut / dissolve / flash / push 等 |
| vfx | text | 视觉特效描述（慢动作/光效/粒子/镜头震动等，写入视频 prompt） |
| ambient | text | 环境音文字描述（必填，如雨声/车流/人群/风声；随视频生成请求提交，不单独生成音频） |
| sfx | text(JSON) | 音效文字条目列表 `[{name, description, timeSec, durationSec, volume}]`（随视频生成请求提交，不单独生成音频） |
| bgm | text(JSON) | 本镜 BGM 提示 `{mood, style, tempo, intensity, volume, cue}`（供整集 BGM 生成） |
| degraded | bool | 是否降级为静态占位镜头（仅视频多次失败后用户手动降级） |
| audio_ref_used | bool | 本次视频是否携带参考音频生成（false 表示已降级为后期配音） |
| video_prompt | text | 实际发送的视频提示词 |
| ref_snapshot | text(JSON) | 参考图/参考音频快照 |
| audio_url / audio_status / audio_asset_id / audio_duration / audio_error | 混合 | 该镜配音 |
| video_url / video_status / video_task_id / video_asset_id / video_cover_url / video_duration / video_error | 混合 | 该镜视频 |
| candidates | text(JSON) | 候选视频（最近 3 个） |
| created_at / updated_at | datetime | |

### 6.7 `ext_short_comic_drama_actor`（租户默认演员库）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(64) PK | |
| tenant_id | varchar(64) index | 租户共享 |
| name | varchar(128) | 演员名称 |
| gender | varchar(16) | 男 / 女 / 其他 |
| age | int | 年龄 |
| era | varchar(32) | 时代：现代 / 民国 / 古装 / 年代 / 未来 / 通用 |
| region | varchar(32) | 地区：大陆 / 港台 / 日韩 / 欧美 / 东南亚 / 其他 / 通用 |
| art_styles | text(JSON) | 适用画风（`["realistic","guoman"]`，空为通用） |
| role_type | varchar(64) | 身份类型（霸总/女主/反派/长辈/侦探等） |
| personality / intro / appearance / costume | text | 性格、简介、外观、服饰 |
| default_voice / default_voice_name | varchar | 默认音色 |
| ref_images | text(JSON) | 参考图列表（多视图 1~4 张） |
| main_image_url | text | 主图 |
| image_status / image_task_id / image_error | varchar/text | 后台 AI 生成定妆图状态（可空） |
| enabled | bool | 是否启用（站点默认演员库仅见启用项） |
| is_preset | bool | 是否内置初始化 |
| sort_order | int | 排序 |
| created_by / updated_by | varchar | 操作人 |
| created_at / updated_at | datetime | |

### 6.8 `ext_short_comic_drama_user_asset`（我的资产：用户级可复用资产）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(64) PK | |
| tenant_id / owner_id | varchar(64) index | 用户私有隔离（跨项目复用） |
| kind | varchar(16) | `character` / `scene` / `prop` |
| name | varchar(128) | 名称 |
| intro / description | text | 角色简介 / 场景、道具描述 |
| gender / age / era / region / role | varchar | 角色字段 |
| personality / appearance / costume | text | 角色字段 |
| atmosphere | varchar(255) | 场景氛围 |
| voice / voice_name / voice_source / voice_design_prompt | varchar/text | 角色音色（preset/upload/design）与 AI 音色描述 |
| voice_preview_text / voice_sample_url / voice_sample_asset_id / voice_sample_duration | varchar/text/float | 设计试听文本、样音（上传或 AI 设计生成，上传不克隆）与时长 |
| main_image_url | text | 主图 |
| ref_images | text(JSON) | 多视图/参考图列表 |
| source_actor_id | varchar(64) | 若来源于默认演员库则记录其 ID |
| created_at / updated_at | datetime | |

### 6.9 `ext_short_comic_drama_seed`（一次性初始化标记）

`tenant_id` 主键 + `created_at`；标识该租户已初始化默认演员库（10 条），删除后不恢复。不做模板表与创作记录表。

## 7. 后端接口设计

宿主统一代理前缀 `/api/v1/client/plugins/short-comic-drama/proxy`。

### 7.1 元信息与共享库（站点只读）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/ping` | 健康检查（免登录，调试） |
| GET | `/meta` | userId、userName、userType、isAdmin |
| GET | `/actors?era=&region=&age_min=&age_max=&gender=&art_style=&keyword=` | 租户启用的默认演员库列表（站点「从资产选择 → 默认演员库」与资产识别匹配用） |
| GET | `/my-assets?kind=character|scene|prop&keyword=` | 当前用户「我的资产」列表（按 owner_id 隔离，跨项目复用） |
| POST/PATCH/DELETE | `/my-assets[/:id]` | 我的资产增删改（保存到我的资产 / 编辑 / 删除） |
| POST | `/dramas/:id/assets/apply` | 将默认演员或我的资产快照复制到项目：`{ kind: 'character'\|'scene'\|'prop', source: 'actor'\|'my_asset', sourceId, targetId? }` |

### 7.2 项目与分集

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/dramas?page=&pageSize=&status=&keyword=` | 当前用户作品分页列表（按 `owner_id` 隔离） |
| POST | `/dramas` | 创建项目草稿（含剧本来源、剧情、基础设定、模型） |
| GET | `/dramas/:id` | 项目详情 + episodes + characters + scenes + shots（可按 episodeId 过滤） |
| PATCH | `/dramas/:id` | 更新项目设定/模型/状态（含对白语言 `dialogue_language`、资产全局设置 `image_provider/image_model/asset_style/character_layout`、视频全局设置 `video_provider/video_model/aspect_ratio/resolution/video_duration`） |
| DELETE | `/dramas/:id` | 级联删除分集、角色、场景、分镜，清理渲染文件 |
| POST | `/dramas/:id/episodes` | 新增分集 |
| PATCH | `/episodes/:eid` | 编辑分集标题/梗概/要点/状态/成片字段 |
| DELETE | `/episodes/:eid` | 删除分集并级联分镜、重排 idx |
| PUT | `/dramas/:id/episodes/reorder` | 分集重新排序 |
| POST | `/episodes/:eid/compose` | 合成该集成片（校验镜头齐全；冲突返回错误） |
| POST | `/dramas/:id/compose-all` | 合并全集合成（要求每集已有成片） |
| POST | `/episodes/:eid/compose/cancel` | 取消合成 |

### 7.3 角色 / 场景 / 分镜

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST/PATCH/DELETE | `/dramas/:id/characters[/:cid]` | 角色增删改（名字/简介/时代/地区/形象列表、音色选择/上传样音/AI 设计、状态） |
| POST/PATCH/DELETE | `/dramas/:id/scenes[/:sid]` | 场景增删改（名字/描述/氛围/主图与多视图、状态） |
| POST/PATCH/DELETE | `/dramas/:id/props[/:pid]` | 道具增删改（名字/描述/图片、状态） |
| POST | `/dramas/:id/assets/save-to-mine` | 将项目角色/场景/道具保存到「我的资产」（`{ kind, targetId }`） |
| POST/PATCH/DELETE | `/episodes/:eid/shots[/:shotId]` | 分镜增删改（字段、配音、视频、候选版本） |
| PUT | `/episodes/:eid/shots/reorder` | 分镜顺序调整 |
| POST | `/dramas/:id/script` | 保存分集与资产识别/建立结果（事务批量 upsert episodes/characters/scenes/props） |

### 7.4 管理页接口（管理员）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/admin/actors?era=&region=&age_min=&age_max=&gender=&art_style=&enabled=&keyword=&page=&pageSize=` | 租户默认演员库列表（含禁用，支持多条件筛选） |
| POST | `/admin/actors` | 新增演员 |
| PUT | `/admin/actors/:id` | 编辑演员（基础字段、参考图列表、默认音色、启用、排序） |
| PATCH | `/admin/actors/:id/status` | 生成定妆图任务结果回写（image_status/task_id/ref_images） |
| DELETE | `/admin/actors/:id` | 删除演员 |

约定：全部 `RequirePrincipal`；管理写接口叠加 `requireDramaAdmin`（`UserType` 为 `member` / `platform_user`）；读写带 `tenant_id`；用户侧带 `owner_id`；响应 `sdk.OK` / `sdk.Fail`。

## 8. AI 能力调用与生成逻辑

### 8.1 编剧/拆集/分镜提示词与结构

**① AI 写剧本 + 拆集识别（或上传剧本直接拆集识别）**：
- 上传/粘贴剧本时只做清洗，不重写正文，要求模型「忠实原文、不改剧情」；若原文语言与项目 `dialogue_language` 不同，在分镜/台词阶段将台词、旁白与字幕翻译为目标对白语言（保留剧情、人名、关键设定不变）；
- AI 写剧本时要求模型按 `dialogue_language` 输出分集剧本与对白；
- 统一输出结构（`episodes/summary/outline` 等叙述可使用对白语言或中文；对白与字幕必须使用 `dialogue_language`）：

```json
{
  "title": "剧名",
  "logline": "一句话卖点",
  "episodes": [
    { "index": 1, "title": "第1集标题", "summary": "本集梗概", "outline": "本集剧情要点/剧本正文", "bgmPlan": "本集 BGM 整体风格/情绪曲线/节奏变化" }
  ],
  "characters": [
    {
      "name": "角色名", "aliases": ["别名"], "gender": "男/女", "age": "25岁",
      "era": "现代/民国/古装/年代/未来/通用", "region": "大陆/日韩/欧美/通用",
      "role": "主角/配角/反派", "intro": "角色简介", "personality": "性格关键词",
      "appearance": "发型、五官、体型、服饰、标志性特征",
      "costume": "服装", "voiceHint": "音色建议"
    }
  ],
  "scenes": [
    { "name": "场景名", "aliases": ["别名"], "description": "环境、陈设、时间、天气", "atmosphere": "光线与氛围" }
  ],
  "props": [
    { "name": "道具名", "aliases": ["别名"], "description": "外观、材质、用途" }
  ]
}
```

**② 分镜生成（按集）**：输入该集 `title/summary/outline` + 项目角色列表（名称/别名/外观/服饰）+ 场景列表/道具列表 + 画风/比例/单镜时长/目标分镜数 + **对白语言 `dialogue_language`**，输出：

```json
{
  "shots": [
    {
      "sceneName": "场景名",
      "characterNames": ["出场角色名"],
      "propNames": ["出场道具名"],
      "shotSize": "特写/近景/中景/全景/远景",
      "cameraMove": "推/拉/摇/移/跟拍/固定",
      "durationSec": 5,
      "action": "动作与表情变化",
      "visualPrompt": "画面主体、动作、表情、场景、构图、光线（不含文字）",
      "dialogue": "台词或旁白（不超过 25 字）",
      "speaker": "角色名 / 旁白 / 无",
      "emotion": "情绪",
      "subtitle": "字幕文本",
      "transition": "cut / dissolve / flash / push",
      "vfx": "视觉特效：如慢动作、镜头轻微震动、逆光光晕、雨滴粒子、闪回叠化等",
      "ambient": "环境音：如雨夜街道雨声、远处车流、霓虹灯电流声（随视频生成请求提交）",
      "sfx": [
        { "name": "玻璃碎裂", "description": "高脚杯落地碎裂声", "timeSec": 1.2, "durationSec": 1.0, "volume": 0.8 }
      ],
      "bgm": {
        "mood": "紧张/悬疑/甜蜜/悲伤/热血/温情",
        "style": "弦乐紧张感/轻快钢琴/古风笛箫/电子鼓点",
        "tempo": "慢/中/快",
        "intensity": "低→中→高（强度变化）",
        "volume": 0.15,
        "cue": "本镜开始淡入，对白时压低，结尾推到高潮"
      }
    }
  ]
}
```

**脚本完整性硬性要求**：
- 角色名、场景名、道具名必须使用已识别资产名（或别名归一）；台词按语速约 4~5 字/秒（英文约 2.5~3 词/秒，日韩语按对应语速）控制在本镜时长内；
- **台词、旁白、字幕（`dialogue`/`subtitle`）必须统一使用项目 `dialogue_language` 指定语言**，不得混用语言；上传剧本原文语言不同时仅翻译台词与字幕，不改变剧情；
- 真人对白镜同样标记 `speaker` 为具体角色并填写台词，后续由「角色参考音色 → 台词配音 → 与参考图一起视频生成」完成口型对白，不单独分流；
- **每镜必须输出并具体分析**：`vfx`（视觉特效）、`ambient`（环境音文字描述）、`sfx`（音效文字数组，0~3 条具体音效，带名称、描述、时间点、时长、音量）、`bgm`（情绪、风格、节奏、强度、音量、起止提示）、`transition`（转场）；不允许只写「安静」「无」「普通」等空泛值；无音效时 `sfx` 为空数组但需在 `ambient`/`bgm` 中说明声音氛围；环境音与音效只作为文字描述随视频生成请求提交，不单独生成音频；
- **每集必须输出 `bgmPlan`**（本集 BGM 整体风格、情绪曲线、节奏变化），供音乐模型生成整集 BGM；
- 分镜解析后做字段校验与默认补齐（详见 8.5），缺失时触发一次补全调用；
- 单镜重写仅传该镜上下文与本集梗概、前后镜摘要，不覆盖其他镜；
- 步骤一选择的「题材」对应内置静态提示词补充，追加到编剧或分镜 system prompt（无后台模板库）。

### 8.2 参考素材与视频提示词

**资产全局生成设置**（步骤三顶部，持久化在项目 `asset_style` / `character_layout` / `image_provider` / `image_model`）：
- 生成模型：使用项目选定的 image 模型（步骤三可改）；
- 生成风格：`asset_style` 为空则跟随项目 `art_style`，否则使用指定风格描述；
- 角色版式 `character_layout` 决定生成数量与提示词：
  - `single` 单视图：生成 1 张正面定妆（半身或全身）；
  - `three_angle` 三视角：生成 3 张（正面、45°侧面、正侧面），首张为主图，后续以首张为 `refImages` 保持人物一致性；
  - `three_view` 三视图：生成 3 张（正面、侧面、背面），同上；
  - `expression_grid` 表情四宫格：生成 1 张四宫格表情集（作为补充参考）。

**角色参考图**：每角色 1~4 张，主图优先；AI 生成 prompt：`{资产生成风格}，{appearance}，{costume}，{版式提示：单视图定妆照 / 45°侧面等}，五官清晰，纯色干净背景，人物设计稿`；真人写实使用「真实摄影定妆照，自然皮肤质感，自然光影」；负面约束「文字、水印、多手指、畸形、多余肢体」。用户上传真人/角色参考图直接采用，AI 生成时若已有用户上传图或该角色已生成主图，则作为 `refImages` 传入保持一致性。

**场景参考图**：AI 生成 prompt：`{画风}，{description}，{atmosphere}，空镜场景概念图，无人物，电影构图，光线明确`；真人写实为「实景摄影」。

**音色参考（三种来源）**：
- `preset` 选择：读取 TTS 模型 `paramDefs.voice.items` 音色（名称/性别/年龄/适用场景/标签），支持试听 `POST /audio/speech/preview`，保存 `voice`、`voice_name`；
- `upload` 上传样音（不克隆）：上传 5~30 秒样音（≤10MB）保存 `voice_sample_url`/`voice_sample_asset_id`、`voice_sample_duration`，**不调用 `voice_clone`、不生成克隆音色、无 `cloned_voice_id`**；可试听；该角色台词镜生成视频时直接把样音作为 `refAudios` 音色参考随视频一起提交（台词文本写入 prompt）；若选用的视频模型无法仅凭样音生成对白音频/口型，提示用户改用内置音色或 AI 设计音色，或回退用默认/旁白 TTS 合成台词音频后与样音一起提交（按模型 `refAudios` 数量上限截断）；
- `design` AI 设计（直接生成音频）：先用 chat 模型根据角色 name/intro/gender/age/era/region/appearance/personality/对白语言生成中文/英文音色描述 `voice_design_prompt`（性别感、年龄感、音调、音色质感、语速、口音、风格关键词），也可由用户手动修改；随后调用 `POST /api/v1/client/ai/audio/generations`（catalog `audio` 模型，`text=试听文本`，`instruct=voice_design_prompt`，`format=mp3`，试听文本默认按对白语言取 1~2 句示例台词并随项目对白语言变化）**直接生成音频样音**，落库为 `voice_sample_url`/`voice_sample_asset_id`；用户试听满意后确认保存 `voice_source='design'`、`voice_design_prompt`；后续该角色台词配音用同一 `audio` 模型以 `instruct=voice_design_prompt`、`text=台词` 直接生成音频（不再走 TTS 内置音色）；重新生成设计音色会覆盖旧样音；无可用 `audio` 模型时禁用「AI 设计」并提示上传样音或选择内置音色；
- **语言匹配**：音色选择时优先展示语言标签与 `dialogue_language` 一致的 TTS 音色（如中文选中文/普通话，英语选英文等）；AI 设计音色的试听文本与后续台词均使用项目对白语言，生成时传给 `audio` 模型的 `text` 为对白语言文本；若所选 TTS 模型无对应语言音色，提示用户并允许继续用现有音色、切换配音模型或改用 AI 设计音色；
- 旁白使用项目 `narrator_voice`；角色台词优先角色 `voice`，未配置回退旁白；`speaker === '无'` 或台词为空跳过配音（`skipped`）。

**每镜参考注入顺序**：
1. `refImages`：出场角色主参考图（每人最多 2 张，按 `characterNames` 顺序）→ 该镜场景主参考图（可附多视图中的关键视角）→ 出场道具图（按 `propNames` 取主图，1 张/道具）→ 全局参考素材/首帧图；总数量建议 ≤6，超出按模型 `inputLimits` 或网关限制按优先级截断；
2. `refAudios`：按该镜各角色音色来源组装（每个音频同时记录 `refAudioDurations`）：
   - 内置音色角色台词：先经 TTS 得到台词音频；
   - AI 设计音色角色台词：经 `audio` 模型（`instruct=voice_design_prompt` + `text=台词`）得到台词音频；
   - 上传样音角色：直接使用 `voice_sample_url` 作为音色参考音频（不克隆、不强制生成 TTS 台词；若模型要求台词驱动音频，可补充默认/旁白 TTS 台词音频一起提交）；
   - 旁白：旁白音色经 TTS 得到音频；
   - 按出场顺序拼接并去重，超出模型参考音频数量上限按优先级截断；无台词且无上传样音时不传；
3. 真人对白镜与动漫对白镜走完全相同的参考注入与视频生成链路，由视频模型根据参考音频直接生成口型与对应人声；
4. 若视频模型不支持参考音频导致任务失败，自动去掉 `refAudios` 重试一次，标记 `audio_ref_used=false`，改用 TTS 后期配音。

**视频提示词**：`{画风描述}，{画幅提示}，{景别}，{运镜}，{visual_prompt}，{action}；出场角色：{角色名+外观/服饰摘要}；场景：{场景名+描述+氛围}；出场道具：{道具名+描述}；情绪：{emotion}；视觉特效：{vfx}；环境音：{ambient}；音效：{sfx 名称+描述+时间点/时长/音量摘要}；BGM 氛围：{bgm.mood/style/tempo}；转场：{transition}；人物一致性高，画面流畅自然，无文字无水印无字幕`；真人写实追加「真实摄影质感，自然光影，电影级镜头语言，皮肤与衣物细节真实」。环境音与音效不做单独音频生成与上传，仅通过以上文字随视频生成请求一起提交；成片合成不再叠加环境音/音效文件，视频原声中的环境声/音效按音轨策略保留。

**参数映射**：视频生成统一使用步骤五「全局视频生成设置」保存到项目的 `video_provider/video_model`、`aspect_ratio`、`resolution`、`video_duration`；`size` 按画幅与清晰度（9:16 → 720x1280 / 1080x1920；16:9 → 1280x720 / 1920x1080；480p/720p/1080p 按模型 `paramDefs` 映射，无对应档位取最接近项并提示）并尽量匹配模型 `paramDefs`；`duration` 取模型时长档位（单镜可覆盖）；`requestId`：`scd-{dramaId}-{img|tts|audio|video|music}-{targetId}-{ts}`。

### 8.3 异步任务、候选版本与进度

- 图片 / 视频任务轮询 `GET /api/v1/client/ai/tasks/:id`（2s 起逐步退避至 4s），成功取 assets 地址与资产 ID 落库；
- 视频保留最近 3 个候选版本，可切换主用版本；失败写入错误字段，支持单镜/批量重试；
- 批量队列：视频并发 1~2、图片并发 2、配音并发 3、BGM 按集串行，展示已完成/总数；
- 模拟进度条：无真实进度按耗时 `95 * (1 - Math.exp(-elapsed / 20))`，定时器 ≤1 秒，封顶 95%，完成/失败后替换真实状态，卸载清理定时器；
- 模型选择：catalog 仅过滤 `enabled === false`，展示厂商 LOGO/名称/输入输出价格，`default: true` 跨厂商置顶并默认选中；参数由 `paramDefs` 动态生成；无可用模型显示空状态。

### 8.4 点数预检与计费

- 站点 C 端所有扣点批次（角色/场景/道具图片、配音、AI 音色设计样音、视频、BGM 生成）提交前调用 `checkPoints(capability, provider, model, quantity, { unit, variant })`：`image` 按张数、`video` 按总秒数、`tts` 按千字符（字数/1000 向上取整）、`audio` 按音频时长/次（AI 音色设计试听与设计音色台词，以模型计价单位为准）、`music` 按首/次；`quantity/unit` 以 catalog 模型计价单位为准；
- `checked && !enough` 时只弹窗「点数不足：本次需要 X 点，当前可用 Y 点」+「取消 / 去充值（`openRecharge()`）」，**不落库、不发起任何 AI 任务**；`checked === false` 放行由服务端兜底；
- 剧本 chat 按 token 实际计费，不弹预检；批量展示预计消耗（quote 成功时）；租户后台/总后台无点数概念。

### 8.5 分镜声音与视觉特效设计（环境音 / 音效 / BGM / 视觉特效）

**分镜阶段校验与补全**：
- 分镜生成/保存时校验每镜 `ambient`、`sfx`（数组）、`vfx`、`bgm`（mood/style/tempo/intensity/volume/cue）、`transition` 以及每集 `bgmPlan`；
- 缺失或明显空泛时，自动调用一次 chat「补全声音与特效设计」仅返回缺失字段并合并；仍失败则填默认值（`transition=cut`、`vfx=无额外特效`、`ambient=环境氛围音`、`bgm` 默认项目情绪、`sfx=[]`）并在 UI 标记「待确认」；
- 单镜重写时同样必须返回完整的声音与特效设计字段。

**环境音与音效（不单独生成，随视频文字提交）**：
- 环境音 `ambient`、音效列表 `sfx`（名称/描述/时间点/时长/音量）、视觉特效 `vfx`、BGM 氛围与转场统一拼入视频生成 prompt，随 `POST /api/v1/client/ai/videos/generations` 请求一起提交，由视频模型原生生成对应环境声与音效；
- 不调用音频生成、不生成或上传环境音/音效音频文件；分镜卡片仅提供文字编辑（环境音描述、音效条目增删改）；
- 成片合成不再单独叠加环境音/音效文件；视频原声中的环境声/音效按音轨策略 `audio_mode` 保留或丢弃。

**BGM 生成**：
- 以集为单位生成：`bgmPlan` + 本集各镜 `bgm` 提示汇总为音乐 prompt（纯音乐、无人声、风格/情绪/节奏/目标时长/强度曲线，按 `music` 模型参数）；
- 调用 `POST /api/v1/client/ai/music/generations`（catalog `music`），保存 `episode.bgm_url`、`bgm_asset_id`、`bgm_status`；
- 支持重新生成、上传替换、试听；音乐模型不可用/失败时不阻断视频生成，合成前提示可上传或跳过 BGM（1.0 按集统一 BGM + 分镜音量/强度提示）。

**视觉特效与转场**：
- `vfx` 写入视频生成 prompt（如慢动作、镜头震动、光效、粒子）；
- 合成阶段对 `transition` 做基础转场（1.0 支持 cut 硬切、dissolve 叠化、flash 闪白，其余按 cut 处理）；降级占位镜头同样应用转场与字幕/BGM。

**合成前检查**：仅检查 BGM 缺失状态，允许用户选择「继续合成（无 BGM）」或返回补齐；环境音/音效无需检查（已随视频提交）。

## 9. 成片合成引擎

### 9.1 输入输出与依赖

- 输入：本集各镜主用视频（含视频原声中的对白/环境音/音效；用户手动降级的占位镜头 `degraded=true` 时取首帧/角色场景图做 5 秒占位）、台词配音、本集 BGM `bgm_url`、镜头转场 `transition`、字幕、音轨策略 `audio_mode`、画幅/清晰度、字幕开关；
- 输出 MP4（H.264 + AAC，`yuv420p`，`faststart`）至插件目录 `renders/<episodeId>-<timestamp>.mp4`，对外 `/storage/apps/short-comic-drama/renders/<file>.mp4`；合集输出 `renders/<dramaId>-all-<ts>.mp4`；
- 依赖系统 `ffmpeg`/`ffprobe`（`CS_FFMPEG_PATH` 或 `exec.LookPath`），当前环境已检测到可用；缺失时返回明确错误。

### 9.2 合成流程

1. 校验本集所有分镜有主用 `video_url`（或合法降级），否则返回缺失镜号列表；
2. 逐镜预处理：统一画布（9:16 1080x1920 / 720x1280；16:9 1920x1080 / 1280x720）、统一 25fps 与 SAR；时长 `d = max(duration_sec, 配音时长+0.4)`，不足冻结末帧补足、超出裁剪；
3. 音轨策略（视频原声含模型生成的环境音/音效与对白）：
   - `mix`（默认）：保留视频原声并叠加 TTS 台词（`amix`），有对白时对视频原声做轻微 ducking（侧链压缩或降低 4~6dB）；视频无原声时仅用 TTS；
   - `tts`：仅使用 TTS 台词（丢弃视频原声，环境音/音效不保留）；
   - `video`：仅使用视频原声，无原声时回退 TTS；
4. 每镜音轨 = 按上述策略处理后的结果，无任何音频时生成静音轨（不单独混入环境音/音效文件）；
5. 转场与拼接：按 `transition` 在镜头间应用基础转场（cut 硬切 / dissolve 叠化 / flash 闪白，其余按 cut）；先统一编码参数再 concat（叠化类转场用 xfade 并保证音画同步），按 idx 顺序输出；进度按已处理镜数/总镜数回写；
6. **BGM 层**：本集 `bgm_url` 循环/裁剪到成片总时长，按 `bgm_volume` 与成片主音轨混音；有对白时做轻微 ducking（侧链压缩或按对白段降低 4~6dB）；无 BGM 且无主音轨时生成静音轨；视频模型已原生生成 BGM 时也按此层叠加或由用户关闭 BGM；
7. 字幕：按 `subtitle || dialogue` 与配音时长生成 ASS/SRT 烧录底部安全区（开关关闭跳过）；降级镜头右下角标「占位」；
8. `ffprobe` 读取时长，写 `video_url/video_duration/cover_url/status=succeeded/progress=100`；
9. 失败记录 `error_msg`、`status=failed`，清理临时文件，保留镜头素材；
10. 合并全集：`POST /dramas/:id/compose-all` 将各集成片按集号 concat（统一编码参数）输出 `collection_url`。

### 9.3 并发与资源

- 每集同时只允许一个合成任务，重复提交返回冲突；独立 goroutine，支持 cancel 终止 ffmpeg；服务重启将遗留 `composing` 置 `failed`；
- 临时目录 `renders/tmp/<episodeId>/` 结束后清理；
- `/storage/...` 相对路径按 `CS_INTERNAL_BASE_URL`（默认 `http://127.0.0.1:8080`）拼内部地址下载后再处理，兼容远程 URL。

## 10. 前端结构与交互契约

### 10.1 工程结构（`web/apps/short-comic-drama/`）

```text
web/apps/short-comic-drama/
├── package.json / vite.config.ts / tsconfig.json
└── src/
    ├── index.ts              # mount：setContext → await ensureCss → createApp；返回 cleanup
    ├── api.ts                # 代理请求、AI 网关、任务轮询、checkPoints、auth、uploadFile、openAssetDetail
    ├── i18n.ts               # 中英双语词条
    ├── App.vue               # 按 context.view 分支：drama / actors
    ├── views/
    │   ├── Workspace.vue         # 创作台六步容器 + 步骤条
    │   ├── WorksList.vue         # 我的作品
    │   ├── MyAssetsView.vue      # 我的资产（用户级角色/场景/道具，可选独立入口/弹窗）
    │   └── ActorLibraryAdmin.vue # 管理页：默认演员库（时代/地区/年龄/性别筛选 + 新增/编辑/删除）
    ├── steps/
    │   ├── ScriptInputStep.vue   # ① 剧本输入（AI写/上传粘贴）+ 模型/对白语言与设定
    │   ├── AssetRecognizeStep.vue# ② 分集与资产识别（角色/场景/道具，库匹配/确认）
    │   ├── AssetBuildStep.vue    # ③ 建立资产（顶部全局生成设置：模型/风格/角色版式；角色/场景/道具 TAB；生成/上传/从资产选择；音色选择/上传/设计）
    │   ├── StoryboardStep.vue    # ④ 分镜生成与编辑（按集 TAB；声音与特效设计区）
    │   ├── VideoGenStep.vue      # ⑤ 全局视频生成设置（模型/画面比例/清晰度）与视频片段生成（批量/单镜、候选、进度）
    │   └── ComposeStep.vue       # ⑥ 视频合成与预览（按集/合集；BGM 与声音检查）
    ├── components/
    │   ├── ModelSelect.vue / VoicePicker.vue / VoiceDesigner.vue
    │   ├── AssetGenSettings.vue  # 资产全局生成设置：image 模型、风格、角色版式
    │   ├── VideoGenSettings.vue  # 视频全局设置：video 模型、画面比例、清晰度、时长档位
    │   ├── AssetPicker.vue       # 从资产选择：我的资产 / 默认演员库（时代/地区/年龄/性别筛选）
    │   ├── AudioDesignPanel.vue  # 每镜声音与特效：环境音/音效文字编辑、BGM 提示、视觉特效、转场（BGM 生成/上传/试听）
    │   ├── CharacterCard.vue / SceneCard.vue / PropCard.vue / ShotCard.vue
    │   └── VideoCoverCard.vue    # 首帧封面卡片（不内嵌 controls）
    ├── prompts.ts            # 剧本/拆集识别/分镜/声音特效补全/设定图/BGM/视频/音色设计提示词
    └── types.ts
```

### 10.2 挂载、样式与路由状态

- `mount(el, ctx)` 先 `setContext(ctx)`、`await ensureCss(ctx.app.code)` 再挂载，返回清理函数；样式按 `style[data-app-css-short-comic-drama]` 幂等注入，复用宿主预加载 `link[data-cs-app]`；
- 管理页切换 TAB 会重新 mount，以 `props.context.view` 当前值为准；
- 创作台状态从 URL 恢复：`?id=<dramaId>&episode=<episodeId>&step=<n>`；刷新、小程序 webview 均可还原。

### 10.3 登录态与跨端

- `request`/`aiRequest`/`streamChat` 统一拦截 401，与登录按钮共用 `requestLogin()`：优先 `ctx.onAuthRequired`；Web 端 `/login?redirect=<当前完整路径>`；手机端 `/pages/login/index?redirect=<uni 路由>`；
- 令牌读取：`ctx.token` → `localStorage['cs:token:site']` / `['cs:token:tenant']` / `['cs:token:platform']`（结合 `ctx.portal`）；站点带 `X-Site-Code`，租户后台带 `X-Tenant-Code`；
- 未登录访问创作台/管理页展示说明 + 登录按钮，不空白不报错；
- 禁止 `window.open` / `<a target="_blank">` / `window.location.href` 跳内置 H5；充值走 `openRecharge()`；
- 成片详情 `ctx.openAssetDetail({ kind:'video', title, url, cover, mime:'video/mp4', prompt, createdAt, mine:true })`，不传 `id/taskId`（无宿主资产 ID）；仅宿主无该能力时回退原文件。

### 10.4 交互与媒体展示

- 列表不内嵌可播放 `<video controls>`：封面用 `cover_url` 或 `<video :src="url + '#t=0.1'" preload="metadata" muted playsinline>` 首帧，点击打开详情/预览弹窗；卡片统一比例紧凑，移动端两列；
- 自定义下拉/弹窗方向自适应，面板 `max-height: 300px` + 内部滚动；
- 移动端单列堆叠、底部固定操作条不溢出，触控目标 ≥40px；
- 后台管理页样式变量带兜底值，不依赖宿主 UI 组件库；亮暗主题与中英文均需检查。

## 11. manifest 草案

```json
{
  "code": "short-comic-drama",
  "name": "短漫剧",
  "icon": "Film",
  "category": "创作",
  "summary": "上传或 AI 编写剧本，自动分集与识别角色/场景/道具资产，基于角色、场景、音色参考逐镜生成真人短剧或漫剧视频并合成成片",
  "description": "支持上传/AI 写剧本（可设对白语言）、自动分集与资产识别、租户默认演员库（时代/地区/年龄/性别筛选；后台仅演员库，支持新增/编辑/删除）、项目角色/场景/道具资产（全局生成模型/风格/角色版式设置；形象可生成/上传/从资产选择，音色可选择/上传/AI 设计直接生成音频）、分镜脚本（环境音/音效/视觉特效/BGM 分析；环境音/音效以文字随视频一起生成）、参考生视频（角色/场景/道具参考图与参考音色音频一起生成，含真人写实对白口型；全局视频模型/画面比例/清晰度设置）、逐镜视频生成与成片合成（TTS 台词/视频原声/BGM 混音、转场与字幕）。",
  "version": "1.0.0",
  "runtime": "process",
  "command": "./short-comic-drama",
  "menus": [
    { "key": "drama", "title": "短漫剧", "path": "/short-comic-drama", "icon": "Film" },
    { "key": "actors", "title": "演员库", "path": "/short-comic-drama/actors", "admin": true }
  ],
  "terminalHandlers": {
    "h5": { "renderer": "native" },
    "wap": { "renderer": "native" },
    "mp-weixin": { "renderer": "webview", "url": "/short-comic-drama" },
    "app": { "renderer": "webview", "url": "/short-comic-drama" }
  },
  "permissions": ["short-comic-drama:drama"],
  "author": "崇胜 AIGC 官方"
}
```

## 12. 异常与边界处理

| 场景 | 处理 |
| --- | --- |
| 上传文件格式/大小超限 | 仅接受 `.txt/.md`，≤200KB；超限提示并拒绝；粘贴正文 ≤50000 字 |
| 上传剧本拆集失败 | 重试一次；仍失败提示手动调整或改用 AI 写剧本 |
| 识别角色与库同名 | 按名称/别名匹配并提示复用或新建，不自动覆盖库条目 |
| 项目修改不影响租户库 | 引用库条目为快照复制，项目内编辑不回写库 |
| 无可用模型 | 对应选择区空状态 + 引导文案，禁止提交并说明原因 |
| 模型返回非 JSON | 提取代码块/括号修复，重试一次；仍失败保留原文 |
| 视频模型不支持参考音频 | 去掉 `refAudios` 重试一次，标记 `audio_ref_used=false`，改用 TTS 后期配音 |
| 参考图超模型限制 | 按优先级（角色主图 → 场景图 → 全局参考）截断 |
| 视频任务超时/失败 | 轮询超时默认 15 分钟标失败可重试；已成功镜头保留 |
| 分镜缺失环境音/音效/特效/BGM 字段 | 自动触发补全调用；仍失败填默认值并标「待确认」，不阻断后续步骤 |
| 对白语言与上传剧本原文语言不同 | 仅将台词/旁白/字幕翻译为目标对白语言，剧情与人名不变；提示已翻译 |
| TTS 模型无对白语言匹配音色 | 提示当前配音模型缺少该语言音色，允许继续使用现有音色或切换 TTS 模型/语言 |
| 资产生成全局模型未配置 | 阻止「生成」并引导在全局生成设置中选择 image 模型；仍可上传或从资产选择 |
| 视频模型不支持所选比例/清晰度 | 按模型 `paramDefs` 取最接近档位生成并提示已自动映射；或引导切换模型 |
| 视频模型未生成环境音/音效 | 环境音、音效仅随视频文字提交，不额外生成或校验；成片不报错 |
| BGM 模型不可用或生成失败 | 标记失败，提示上传/跳过；合成前校验清单允许继续合成 |
| 某镜无配音或视频无原声 | 按音轨策略跳过对应层；成片仍输出有效静音轨 |
| 生成中刷新/离开 | 状态与 taskId 落库，按 taskId 续查；过期失败可重试 |
| 合成缺镜头视频 | 返回缺失镜号并高亮，不启动 ffmpeg |
| 合成中断/服务重启 | 启动时将遗留 `composing` 置 `failed`，提示重新合成 |
| ffmpeg 缺失 | 返回明确错误「未检测到 ffmpeg，请安装后重试」，素材与预览不受影响 |
| 点数不足 | 预检拦截弹窗，不落库、不发任何 AI 任务 |
| 删除项目/分集 | 二次确认；级联删除并尽力清理渲染文件 |
| 越权/跨租户 | 查询带 `tenant_id`；普通成员不可访问他人项目；管理接口非管理员拒绝；我的资产严格按 `owner_id` 隔离 |
| 管理员禁用/删除演员 | 已引用到项目的角色快照不受影响；站点默认演员库后续不可再选 |
| 我的资产同名 | 允许同名但提示；选择时展示主图与简介区分；引用为快照不影响原资产 |
| AI 音色设计失败/无可用 audio 模型 | 提示重新生成、修改音色描述，或改用上传样音/内置音色；已保存角色资产不受影响 |
| 上传样音角色生成对白 | 上传样音直接作为 `refAudios` 音色参考随视频提交（不克隆）；模型不支持仅凭样音生成对白时，提示改用内置音色/AI 设计音色或回退默认/旁白 TTS 台词音频 |

## 13. 交付物与验收标准

1. 运行包 `dist/short-comic-drama-1.0.0.zip`（`manifest.json`、二进制、`module.mjs`、`module.css`）；
2. 源码包 `dist/short-comic-drama-1.0.0-src.zip`（根目录 `short-comic-drama-source/`，含 manifest、module.mjs、module.css、`backend/` 可独立 `go build`）；
3. `scripts/build.ps1`、`scripts/verify.ps1`、`scripts/pack.ps1` 全部通过；
4. 自检覆盖：表名前缀、`sdk.Run` 入口、鉴权与租户隔离、管理员写接口校验、无禁用依赖、manifest 白名单、前端代理/主题/双语/登录态/点数预检/进度模拟/下拉方向/样式注入/资产详情等契约；亮暗主题与中英文人工核对。

## 14. 已确认决策

以下方案已确认，按此开始开发（其中「上传样音不走 `voice_clone` 克隆」已按最新意见更新）：

1. **演员库**：后台仅做演员库（新增、编辑、删除，无模板管理/创作记录；场景/道具仅用户自己的资产）；筛选维度按「时代（现代/民国/古装/年代/未来/通用）、地区（大陆/港台/日韩/欧美/东南亚/其他/通用）、年龄、性别、画风」，首次为每个租户初始化 10 个内置演员（见 5.3 示例）。是否确认？
2. **AI 音色设计**：已改为直接生成音频——根据角色信息/用户输入生成音色描述 + 试听文本，调用 catalog `audio` 能力（`/api/v1/client/ai/audio/generations`，`text=试听文本`，`instruct=音色描述`）直接生成样音试听；确认后保存 `voice_source=design`，后续台词用同一 `audio` 模型 + `instruct=音色描述` 直接合成；无 `audio` 模型时禁用并引导上传样音或选择内置音色。是否确认？
3. **我的资产**：按用户级私有库（跨项目复用，保存项目资产到我的资产，资产选择弹窗可选「我的资产」与「默认演员库」）实现，是否符合预期？场景主图/多视图、道具图片的「从资产选择」是否仅取「我的资产」与本项目图片即可？
4. **音色参考与视频生成**：真人对白与动漫对白统一用「参考音色音频 + 参考图直接视频生成」（不使用数字人能力）；**上传样音不走 `voice_clone` 克隆**，直接保存为样音并作为 `refAudios` 音色参考随视频片段一起提交；内置音色走 TTS、AI 设计走 `audio` 模型直接生成台词音频；模型不支持仅凭样音生成对白时提示改用内置/AI 设计音色或回退 TTS 台词音频。
5. **命名与其余范围**：`short-comic-drama` / 「短漫剧」/ `Film` / 分类「创作」/ 默认画风含「真人写实」；后台仅 1 个管理菜单「演员库」；剧本上传 1.0 支持粘贴 + `.txt/.md`（是否需要 `.docx`）？BGM 按「按集用 `music` 能力生成 + 支持上传替换」设计，是否确认？
6. **环境音/音效**：分镜脚本仍必须完整分析环境音、音效列表、视觉特效、BGM 提示与转场；但环境音与音效不单独生成或上传音频，只作为文字描述随视频生成请求一起提交，由视频模型原生生成；BGM 仍按集用 `music` 能力生成并支持上传，模型不可用时不阻断视频生成与合成。是否确认？
7. **对白语言与全局生成设置**：剧本分析可设对白语言（中文/英语/日语/韩语/粤语，默认中文；上传剧本语言不同时仅翻译台词/字幕、不改剧情）；资产列表顶部全局设置「图片生成模型、风格（跟随项目画风或指定）、角色版式（单视图/三视角/三视图/表情四宫格）」；视频片段生成顶部全局设置「视频生成模型、画面比例、清晰度（及模型时长档位）」，修改持久化到项目并影响后续生成。选项与交互是否符合预期？



