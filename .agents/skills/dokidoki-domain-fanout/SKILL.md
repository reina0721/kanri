---
name: dokidoki-domain-fanout
description: Use when a task spans many independent extension leaves or packages in dokidoki (such as cross-domain migrations, repository-wide audits, or multi-batch upgrades) to orchestrate parallel subagents with disjoint write scopes or run fresh-context Ralph iterative rounds without context rot.
---

# DokiDoki 多域分片扇出与长批次 `Ralph` 迭代工作流

当单个大任务需要横切多个扩展叶（例如 5 大业务域 20 个叶的批量改造或全仓审查）时，单会话串行推进会导致上下文急剧膨胀与后期质量退化。按规模选择以下两种编排模式之一。

## 模式 A：同工作树单主控 + 多 Subagent 分片扇出（适合 2–8 个互不重叠子域）

主控 Agent（Coordinator）与所有子 Agent 共享当前隔离 Worktree，必须遵守以下四步协议：

1. **主控先锁共享底座（Phase 0 — Single Writer）**：
   - 由主控独自完成 `backend/contracts/`、`backend/extensions/assemble/` 及 `backend/tests/arch/` 红线守卫的修改，确保契约固定且静态守卫已能检出待迁移项。
2. **切分互不重叠 `writeScopes` 并发派发（Phase 1 — Disjoint Fanout）**：
   - 按业务大类或独立叶目录切分写域（例如 Subagent 1 仅写 `extensions/domains/identity/*`，Subagent 2 仅写 `extensions/domains/community/*`，Subagent 3 仅写 `extensions/domains/video/*`）。
   - 在每个子 Agent 的委派提示词中明确写入三条硬禁令：
     - **严禁**修改分配目录之外的任何文件；
     - **严禁**运行 `extcatalog generate`、全局格式化脚本或修改 `backend/go.mod`、`profile.json`、`catalog_gen.go`（防止并发进程无冲突检测地互相覆盖）；
     - 仅运行本分片的 `--fast test` 单测并汇报修改文件清单与测试输出。
   - 一次性并发启动所有独立子 Agent 后立即结束当前轮次等待唤醒，不要轮询或休眠。
3. **主控独立验真与统一生成（Phase 2 — Trust but Verify）**：
   - **子 Agent 的自报“已完成”仅代表意图，不代表代码树真相**。主控收到全部结果后，必须亲自执行：
     - `git status --short` 与 `git diff --stat` 核查无越界编辑；
     - 统一运行一次 `./tools/go run ./tools/extcatalog generate -profile serverfull`；
     - 运行 `make arch-static` 与 `make gate-auto`。

## 模式 B：全新上下文 `Ralph` 迭代循环（适合 8+ 批次的超长演进）

当改造批次极多、单会话难以承载全部历史时，采用 **Fresh-Agent Iterative Loop（`Ralph` 模式）**：

1. **不继承对话历史**：每一轮（Round）启动一个全新干净上下文的子 Agent 处理一个有界批次，**只有磁盘已提交代码状态 + 上一轮留下的有界结构化交接单（≤16 KB）跨越轮次**。
2. **严格交接单 Schema**：每个 Round 结束时必须输出且仅输出满足以下约束的结构化报告：
   - `status`: `continue` | `complete` | `blocked`
   - `summary`: 本轮已落盘的精确模块与提交摘要
   - `evidence`: 本轮实际执行并通过的门禁命令与结果计数（`complete` 态必填）
   - `nextSteps`: 下一轮待处理的精确叶目录清单（`continue` 态必填，`complete` 态必须为空）
   - `blocker`: 具体阻碍原因与代码定位（`blocked` 态必填）
3. **外层确定性门禁认证**：主控在每轮交接后独立运行 `arch-static` / `gate-auto` 验证当前工作树状态正常并做检查点提交，再启动下一轮全新子 Agent；任一轮门禁变红立即停止循环修缮，绝不带病滚入下一轮。
