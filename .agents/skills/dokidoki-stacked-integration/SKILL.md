---
name: dokidoki-stacked-integration
description: Use when syncing, rebasing, resolving generated-file conflicts, responding to code review comments, writing pull request descriptions, or landing stacked or parallel branches in dokidoki.
---

# DokiDoki 堆叠分支同步、评审返修与合流收口工作流

当架构重构与业务扩展（或上下游分层重构）构成依赖链 `main <- stack-0-seam <- stack-1-arch <- stack-2-ext` 时，使用本工作流管理同步、解冲突、返修与交付说明。

## 1. 启用 `rerere` 的级联变基与租约保护

1. 确认当前工作树干净且已开启冲突记忆复用：
   ```sh
   git config rerere.enabled true
   git status --short --branch
   ```
2. 自底向上逐层变基刷新（绝不默认使用会产生交叉合并节点的 merge-forward，除非仓库作者明确要求保留合并检查点）：
   - 先更新底层分支，验证通过后再将子分支 `git rebase <updated-parent-branch>`；
   - Git 自动套用 `rerere` 记录的解决方案后仍停留在未暂存态，**必须逐处核查语义在当前基线下依然成立后再 `git add`**。
3. 任何改写历史的远端推送必须携带精确租约保护：
   ```sh
   git push --force-with-lease=<branch>:<observed-remote-oid>
   ```
   远端引用若在此期间被他人推进，立即中止并重新核查，**严禁使用裸 `--force`**。

## 2. 生成文件与全局底账的零手改解冲突法

变基过程中若以下文件发生冲突，**严禁手工拼接冲突标记**：
- `backend/extensions/catalog/*/catalog_gen.go`
- `backend/docs/specs/surface-lock.json`

标准解法：
1. 先正确合并声明真源（各叶 `extension.json`、`openapi.yaml`、`profile.json` 与 Go 源码）；
2. 直接采用基线版本覆盖生成文件以消除冲突标记，随后在 `backend/` 下运行生成器重算：
   ```sh
   ./tools/go run ./tools/extcatalog generate -profile serverfull
   ./tools/go --fast run ./tools/surfacecheck record
   ```
3. 运行 `make check` 与 [dokidoki-scoped-gates](../dokidoki-scoped-gates/SKILL.md) 确认生成结果与源码 100% 一致。

## 3. 堆叠链上的评审意见返修原则

- **回引入层修复**：若评审意见指出的缺陷是由下层 `stack-1-arch` 引入，**必须回到 `stack-1-arch` 自己的 Worktree 中修复并追加独立提交**，再沿堆叠向上变基传播到 `stack-2-ext`；严禁在顶层分支打补丁掩盖下层缺陷。
- **对委派修复独立验真**：若将返修委派给子 Agent，主控必须在真实代码树上复跑门禁并核查回归测试的负向对照。

## 4. 架构可审性 PR 描述规范

每个独立或堆叠层 PR 描述（仅覆盖该层相对于直接父分支的增量）固定采用以下四节结构：

1. `## Motivation`：一句话陈述解决的问题及关联任务/议题。
2. `## Changes`：
   - **Interface & Surface changes**：列出路由、OpenAPI、配置键、存储描述符/驱动槽位、能力版本或持久化字段变化（无则写 `None`）。
   - **Behavior changes**：列出用户、调用方或运维可观测的行为变化（无则写 `None`）。
   - **Module responsibilities and dependencies**：直接依据真实 `git diff` 列出新增/修改扩展叶或模块的单句职责表、新增/移除的能力依赖边 `Consumer -> Provider (capability@major)`，并显式声明**无反向循环边**。
3. `## Testing`：
   - 按变更类型给出**测试设计**（行为变更列「场景 × 改前 × 改后 × 覆盖用例」矩阵；纯重构列等价性保障与守卫；性能变更列同环境前后实测对比）；
   - 仅列出已实跑通过的命令与输出摘要。
4. `## AI Usage`：按 `breakdown 问题拆解`、`design 方案设计`、`testing 验收测试`、`implementation 技术实现`、`review 评审处理` 五个阶段如实记录人机决策分工级别（`hint` / `assist` / `pair` / `copilot` / `auto`）与关键决策归属。
