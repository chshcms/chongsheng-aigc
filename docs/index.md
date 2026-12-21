---
layout: home

hero:
  name: 崇胜AIGC
  text: 多租户 AI 应用中台
  tagline: 应用市场 · 页面装修 · 双账本计费 · 智能体与知识库
  actions:
    - theme: brand
      text: 阅读架构
      link: /01-architecture
    - theme: alt
      text: 查看路线图
      link: /07-roadmap

features:
  - title: 多租户内核
    details: 平台库 / 独立库 / 共享库三种隔离模式，开户、迁移与权限菜单自动同步。
  - title: AI 能力网关
    details: 对话、图片、视频、语音、音乐统一接入，支持 OpenAI 兼容与 Mock 模型。
  - title: 商业化闭环
    details: 三层价目、用量快照、报价模拟、对账告警、C 端会员与钱包计费。
  - title: 智能体与知识库
    details: 混合检索与引用、工作流节点、人工审批挂起恢复与运行轨迹。
  - title: AI 合规水印
    details: 图片、视频、音频显式水印 + GB 45438-2025 国标隐式标识，按站点与会员策略生效。
  - title: 页面装修
    details: 17 种物料、拖拽排序、撤销重做与模板市场，站点渲染兼容未知物料。
  - title: 可私有化部署
    details: Compose 一键部署、Helm Chart、Prometheus 指标与 Grafana 看板模板。
---

## 文档导航

| 文档 | 内容 |
| --- | --- |
| [快速开始](./09-quickstart.md) | 本地启动、可选组件配置与示例应用打包 |
| [常见问题](./10-faq.md) | 部署、账号、AI 能力、应用市场与前端排障 |
| [发布验证](./11-release-verification.md) | E2E、k6、覆盖率、备份恢复与隔离模式验收 |
| [手动更新指南](./13-upgrade.md) | 拉取源码、重建前后端、更新插件与回滚步骤 |
| [整体架构](./01-architecture.md) | 分层、模块契约、请求链路与隔离模式 |
| [后端设计](./02-backend.md) | 模块 API、计费、队列、AI 网关 |
| [插件与应用市场](./03-plugin-market.md) | 应用包、安装升级、前端模块契约 |
| [页面装修](./04-page-builder.md) | 物料体系、发布与渲染 |
| [数据模型](./05-data-model.md) | 核心表与多租户字段 |
| [前端设计](./06-frontend.md) | 三端结构、权限与动态路由 |
| [路线图](./07-roadmap.md) | P0–P8 阶段目标与验收 |
| [工程与运维](./08-engineering.md) | 分支、CI、部署、发布与检查清单 |

## 本地预览文档站

```bash
cd docs
pnpm install
pnpm docs:dev
```
