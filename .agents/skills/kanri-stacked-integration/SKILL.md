---
name: kanri-stacked-integration
description: >-
  Use when syncing, rebasing, resolving generated-file conflicts, responding to code
  review comments, writing pull request descriptions, or landing stacked or parallel
  branches in Kanri.
---

# Kanri 堆叠分支同步、评审返修与合流收口工作流

当架构重构与业务扩展（或上下游分层演进）构成依赖链 `main <- stack-0-seam <- stack-1-arch <- stack-2-ext` 时，按本工作流处理同步、解冲突、返修与交付说明。

## 1. 启用 `rerere` 的级联变基与远端租约保护

1. 确认当前工作树干净并开启冲突记忆复用：
   ```sh
   git config rerere.enabled true
   git status --short --branch
   ```
2. 自底向上逐层线性变基刷新（默认不使用会产生交叉合并节点的 merge-forward）：
   - 先更新底层分支并验证通过，再将子分支执行 `git rebase <updated-parent-branch>`；
   - Git 自动套用 `rerere` 记录的解决方案后仍停留在未暂存态，逐处核查语义在当前基线下依然成立后再执行 `git add`。
3. 改写历史的远端推送携带精确租约保护：
   ```sh
   git push --force-with-lease=<branch>:<observed-remote-oid>
   ```
   若远端引用在此期间已被推进，立即停下核查，不使用裸 `--force` 覆盖他人提交。

## 2. 生成文件与全局底账的重新生成解冲突法

变基过程中若以下机器生成文件发生冲突，不手工拼接冲突标记：
- `backend/extensions/catalog/*/catalog_gen.go`
- `backend/extensions/catalog/serverfull/openapi.generated.json`（及后续演进的 `backend/.cache/final-openapi.yaml`）
- `backend/docs/specs/surface-lock.json`
- `web/src/lib/api/generated.d.ts`、`console/src/lib/api-generated.d.ts`、`console/src/routeTree.gen.ts`

标准处置顺序：
1. 先合并声明真源（各叶 `extension.json`、`openapi.yaml`、`profile.json` 与源码）；
2. 用基线版本覆盖生成文件消除冲突标记，随后在 `backend/` 下重跑生成器（触碰 OpenAPI 时同步在 `web/` 与 `console/` 运行 `pnpm run api:generate`）：
   ```sh
   ./tools/go run ./tools/extcatalog generate -profile serverfull
   ./tools/go run ./tools/extcatalog openapi -root . -profile serverfull -out extensions/catalog/serverfull/openapi.generated.json
   ./tools/go --fast run ./tools/surfacecheck record
   ```
3. 运行 `make check` 与 [kanri-scoped-gates](../kanri-scoped-gates/SKILL.md) 确认生成结果与源码完全一致。

## 3. 堆叠链上的评审意见返修

- **回引入层修复**：若评审指出的问题由下层 `stack-1-arch` 引入，回到 `stack-1-arch` 所属 Worktree 修复并追加提交，再沿堆叠链向上变基传播至 `stack-2-ext`，不在顶层分支打掩盖式补丁。
- **委派修复独立验真**：将返修委派给子 Agent 后，主控在真实代码树上复跑门禁并核查回归测试的负向对照。

## 4. 架构可审性 PR 描述结构

每个独立或堆叠层 PR 描述（仅覆盖该层相对于直接父分支的增量）采用四节结构：

1. `## Motivation`：一句话陈述解决的问题及关联任务或方案文档。
2. `## Changes`：
   - **Interface & Surface changes**：列出路由、OpenAPI、配置键、`storage.descriptors`、能力版本或 `ds:` 持久化字段变化（无则写 `None`）。
   - **Behavior changes**：列出用户、调用方或运维可观测的行为变化（无则写 `None`）。
   - **Module responsibilities and dependencies**：依据真实 `git diff` 列出新增/修改扩展叶或前端模块的单句职责表、新增/移除的能力依赖边 `Consumer -> Provider (capability@major)`，并确认无反向循环边。
3. `## Testing`：
   - 按变更类型给出测试设计（行为变更列「场景 × 改前 × 改后 × 覆盖用例」矩阵；纯重构列等价性保障与守卫；性能变更列同环境前后测量卡对比）；
   - 如实列出已实跑通过的命令与输出摘要。
4. `## AI Usage`：按 `breakdown 问题拆解`、`design 方案设计`、`testing 验收测试`、`implementation 技术实现`、`review 评审处理` 五阶段如实记录人机协作分工（`hint` / `assist` / `pair` / `copilot` / `auto`）与关键决策归属。
