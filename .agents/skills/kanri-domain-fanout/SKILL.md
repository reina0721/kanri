---
name: kanri-domain-fanout
description: >-
  Use when a task spans many independent extension leaves, packages, or feature modules
  in Kanri (such as cross-domain migrations, repository-wide audits, leaf README rollouts,
  or multi-batch upgrades) to orchestrate parallel subagents with disjoint write scopes
  or run fresh-context Ralph iterative rounds without context rot.
---

# Kanri 多域分片扇出与长批次 `Ralph` 迭代工作流

当单个大任务横切多个扩展叶或前端业务域（例如全仓扩展叶说明书补齐、多域契约迁移或跨工作区重构）时，单会话串行推进容易造成上下文膨胀与后期质量滑坡。按任务规模选用以下两种编排方式之一。

## 模式 A：同工作树单主控 + 多 Subagent 分片扇出（适合 2–8 个互不重叠子域）

主控 Agent（Coordinator）与各子 Agent 协同推进时遵循三步协议：

1. **主控先立共享底座（Phase 0 — Single Writer）**：
   - 由主控先完成 `backend/contracts/`、`backend/extensions/assemble/`、`backend/tests/arch/`（或前端 `packages/` 共享层与 `tests/arch/`）契约及守卫修改，确保底座接口固定且静态守卫已能精确检出待迁移项。
2. **切分互不重叠 `writeScopes` 并发派发（Phase 1 — Disjoint Fanout）**：
   - 按业务大类或独立模块目录切分互不交叠的写域（例如 Subagent 1 负责 `extensions/domains/identity/*`，Subagent 2 负责 `extensions/domains/library/*`，Subagent 3 负责 `extensions/domains/site/*`）；
   - 在每个子 Agent 的任务说明中明确交代三项边界：
     - 仅在分配的专属目录内读写修改，不触碰范围外文件；
     - 不在子任务内运行 `extcatalog generate`、全局格式化或修改 `backend/go.mod`、`profile.json`、`catalog_gen.go`、`surface-lock.json` 等全局汇聚文件，避免并发写覆盖；
     - 仅运行本分片局部快测并回报修改文件清单与实测输出。
   - 一次性并发启动独立子 Agent 后等待汇合结果，不做空转轮询。
3. **主控独立验真与统一收口（Phase 2 — Trust but Verify）**：
   - 子 Agent 的完成汇报仅作线索，主控收到全部结果后亲自核验代码树真实状态：
     - 检查 `git status --short` 与 `git diff --stat` 确认无越界编辑；
     - 统一运行一次 `./tools/go run ./tools/extcatalog generate -profile serverfull`；
     - 运行 `make arch-static`、`make gate-auto` 与 `make doccheck`。

## 模式 B：全新上下文 `Ralph` 迭代循环（适合 8+ 批次的超长演进）

当改造波次较多（如横跨 `project_plan/<epic>/` 多个分期波次或数十个模块）时，采用 **Fresh-Agent Iterative Loop（`Ralph` 模式）**：

1. **跨轮零历史包袱**：每一轮（Round）以干净上下文处理一个有界批次，仅依靠**磁盘已验证代码状态 + 上一轮留下的结构化交接单（≤16 KB）**衔接上下文。
2. **结构化交接单字段**：每轮结束时输出清晰可核验的交接记录：
   - `status`: `continue` | `complete` | `blocked`
   - `summary`: 本轮已落盘的精确模块与变更摘要
   - `evidence`: 本轮实际执行并通过的门禁命令与结果计数（`complete` 态必填）
   - `nextSteps`: 下一轮待处理的精确模块目录清单（`continue` 态必填，`complete` 态为空）
   - `blocker`: 具体阻碍原因与代码定位（`blocked` 态必填）
3. **每轮确定性门禁把关**：主控在每轮交接后独立运行 `make arch-static` / `make gate-auto`（或对应前端工作区门禁）验证绿灯并记录检查点，再进入下一轮；任一轮门禁未过则当轮止血修复，不把隐患带入下一波次。
