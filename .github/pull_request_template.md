## 变更说明

<!-- 说明为什么需要这个改动，以及它解决了什么问题 -->

## 变更类型

- [ ] 新功能
- [ ] 缺陷修复
- [ ] 重构 / 性能优化
- [ ] 文档 / 示例
- [ ] 破坏性变更（请在下方说明升级方式）

## 影响范围

<!-- 涉及的模块、接口、数据库迁移、前端页面 -->

## 验证方式

<!-- 贴出执行的命令与结果，或截图/录屏 -->

- [ ] `cd server && gofmt -l . && go build ./... && go test ./internal/...`
- [ ] `cd web && pnpm -r typecheck`
- [ ] `pnpm --filter @cs/admin build:tenant`
- [ ] `pnpm --filter @cs/site build`
- [ ] 涉及文档站时执行 `cd docs && pnpm docs:build`

## 关联 Issue

<!-- 例如：Closes #123 -->

## 检查清单

- [ ] 新增/修改的接口声明了 audience 与权限，并保持多租户隔离
- [ ] 可选外部依赖（模型、向量库、存储）不可用时仍可降级运行
- [ ] 涉及数据结构变更时已新增版本化 Migration，未修改历史迁移
- [ ] 已同步更新相关文档与 CHANGELOG（如适用）
