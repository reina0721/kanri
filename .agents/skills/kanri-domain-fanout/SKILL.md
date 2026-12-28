---
name: kanri-domain-fanout
description: >-
  Use when a task spans many independent extension leaves, packages, or feature modules
  in Kanri (such as cross-domain migrations, repository-wide audits, leaf README rollouts,
  or multi-batch upgrades) to orchestrate parallel subagents with disjoint write scopes,
  shared .agents/scratch/ memory, Gen-3 three-part prefix-cached prompts, blind-diff
  falsification reviews, or fresh-context Ralph iterative rounds without context rot.
---

# Kanri 多域分片扇出与长批次 `Ralph` 迭代工作流

当单个大任务横切多个扩展叶、前端业务域或跨端工作区时，单会话串行推进容易引发上下文膨胀与中后期注意力衰减。本工作流通过工作区共享记忆、前静后动三段提示词协议与盲审差分证伪，按任务规模选用同工作树分片扇出或全新上下文 `Ralph` 迭代。

## 共享记忆总线：`.agents/scratch/` 消除跨代理脑裂

多子代理各自写入隔离的 `brain/<child-id>/scratch/` 会导致接缝状态、契约白名单与已验证结论互相不可见。跨代理共享工作记忆统一沉淀在仓库根目录的 `.agents/scratch/`（已在 `.gitignore` 忽略，且由 `doccheck` 自动排除）：

- **共享只读基线（单主控维护）**：
  - `.agents/scratch/notebook.md`：L1 扁平单行原子摘要（`[phase] verified outcome -> file:line | details/artifact`），无标题、无长段落，严格区分工具实证事实与待验假设；
  - `.agents/scratch/stage1_arch_seams.md` 与 `.agents/scratch/details/*`：锁定后的公共接口清单、脚本提取的正例白名单（合法导出符号、生成 OpenAPI `paths`/`components`、设计令牌）与 L2 详细诊断转储；
  - `.agents/scratch/.fanout-netwrite.lock`：并发净写期带 TTL（建议 20 分钟，避免中断后死锁）的生命周期锁，用于在扇出期内阻止分片并发触发全仓重构建。
- **分片互斥输出（单分片只写己槽）**：
  - 所有并行分片将 `.agents/scratch/notebook.md` 与共享接缝清单视为只读输入；
  - 源码与文档直接通过 `write_file` / `edit_file` 落盘（Code-Outside-JSON），分片交接结果仅写至 `.agents/scratch/shards/<shard-id>.json`（`<= 2 KB` 标量元数据、已验证锚点与文件路径指针）；
  - 汇合阶段仅由单一主控将核验后的单行摘要合并追加至 `.agents/scratch/notebook.md`。

## 三段式子代理提示词架构（前缀缓存 + 创作者温度兼得）

派发并行子代理或编排 `run_workflow` 工作者时，按“前静后动”顺序组织提示词，兼顾多轮工具调用的前缀 KV 缓存复用与 `creator-craft-ethos` 团队创作温度：

1. **`<static_workspace_contract>`（顶部逐字节一致前缀）**：
   - 所有同波兄弟分片共享完全一致的静态头部，最大化 `cache_read_tokens` 命中率；
   - 以脚本提取的**正例闭集白名单**（如允许导入的共享包导出清单、OpenAPI 生成契约路径、视觉令牌与已锁定的接缝接口）和平实因果不变量替代反复堆砌的否定式训话禁令。
2. **`<grounding_and_abstention_protocol>`（中段求真与显式弃权协议）**：
   - 要求每个分片在交接 JSON 中附带 `verifiedAnchors`（实际核对过的 OpenAPI Schema、后端处理器或共享契约的 `file:line` 锚点）；
   - 提供显式弃权出口：当上游契约、路由、共享原语或字段定义缺失时，立即返回 `status: "blocked_seam_gap"` 与 `missingSymbols` 清单交由主控补缝，避免私造影子 DTO、猜测字段名或堆叠兼容垫片；
   - 约定 Code-Outside-JSON 纪律：所有代码修改直接写盘，交接 JSON 体积控制在 `<= 2 KB` 以内，仅携带状态、修改路径、锚点与局部检查输出。
3. **`<task_slice>`（底部动态角色与专属切片）**：
   - 承载本分片的工位身份与 `creator-craft-ethos` 创作心气、严格互斥的 `writeScope`（精确目录/文件列表）、允许执行的轻量单目录快检（如 `<80ms` 的 `node .agents/scratch/micro-lint.mjs <scope>`）以及本切片专属证伪靶标。

## 模式 A：同工作树单主控 + 多 Subagent 分片扇出（适合 2–10 个互不重叠子域）

1. **Phase 0 — 单写者立缝与抽白名单（Single Writer Seam Lock）**：
   - 主控先行完成共享契约与守卫落盘（后端 `backend/contracts/`、`backend/extensions/assemble/`、`backend/tests/arch/`，或前端 `frontend/packages/` 共享底座与 `frontend/tests/arch/`），并用短脚本将关键导出/OpenAPI 闭集写入 `.agents/scratch/stage1_arch_seams.md`。
2. **Phase 1 — 互斥写域并发扇出与流水线重叠（Disjoint Fanout + Pipeline Overlap）**：
   - 按独立扩展叶、业务域或工作区文档切分互不重叠的 `writeScope`（例如并行推进前端功能分片与纯 Markdown 文档/技能分片），写入 `.agents/scratch/.fanout-netwrite.lock` 后一次性并发启动全部子代理；
   - 分片在各自 `writeScope` 内改盘，不运行 `extcatalog generate`、不修改 `go.mod` / `profile.json` / `catalog_gen.go` / `surface-lock.json` 等全局汇聚文件，也不并发运行全仓 `next build` 或 `go test ./...`，仅运行单目录快检并写回 `.agents/scratch/shards/<id>.json`。
   - 使用 `run_workflow` 编排多波并行时，在 `parallel()` 回调内隔离单分片异常（先 `except BudgetExceeded: raise`，再 `except Exception` 兜底防止连坐取消）；工作树存在未提交改动时优先使用 `workspace="inherit"` 配合互斥写域（避免 `workspace="share"`/`"branch"` 在返回瞬间回收工作树丢代码）；`agent(model=...)` 仅传 `"inherit" | "flash_lite" | "flash" | "pro"`；跨轮修复与复验复用同一个持久化评审者句柄。
3. **Phase 2 — 主控独立验真、盲审差分证伪与统一收口**：
   - 解除 `.agents/scratch/.fanout-netwrite.lock`，核对 `git status --short`、`git diff --stat` 与全部 `.agents/scratch/shards/*.json` 确认零越界、零未解 `blocked_seam_gap`；
   - 由主控统一执行一次生成与全量/受影响闭包门禁（后端：`./tools/go run ./tools/extcatalog generate -profile serverfull`、`make arch-static`、`make gate-auto`、`make doccheck`；前端：Linux 原生卷并发执行 `sync:*:check`、`test:arch`、`typecheck`、`build`、`build:desktop`）；
   - **盲审差分证伪与跨实验室复核**：剥离实现方自评摘要，仅向只读复核伙伴（`spi-arch-auditor`、`ui-craft-reviewer`）以及可选的跨模型 `codex` 子代理（Windows 宿主机工作目录 `d:\projects\kanri`）传递原始 `git diff`（或精确路径）、核心不变量与具体对抗靶标（如后端 `DisallowUnknownFields()` 字段对齐、SSR/CSR 首帧水合一致性、单组件树挂载唯一性、并发停机排空），要求每项靶标要么给出 `file:line` 反例，要么指明阻断该缺陷的确切守卫 `file:line`；确凿缺陷原地根治并沉淀为永久架构门禁。

## 模式 B：全新上下文 `Ralph` 迭代循环（适合 8+ 批次的超长演进）

当改造波次较多（如横跨 `project_plan/<epic>/` 多期波次或数十个模块）时，采用 **Fresh-Agent Iterative Loop（`Ralph` 模式）**：

1. **跨轮零历史包袱**：每一轮（Round）以干净上下文处理一个有界批次，仅依靠**磁盘已验证代码状态 + `.agents/scratch/` 扁平索引与上一轮结构化交接单（`<= 2 KB` 标量与指针，上限不超过 16 KB）**衔接上下文。
2. **结构化交接单字段**：
   - `status`：`continue` | `complete` | `blocked_seam_gap` | `blocked`
   - `summary`：本轮已落盘的精确模块与变更摘要（不含源码正文）
   - `verifiedAnchors`：本轮核对过的契约/源码 `file:line` 实证锚点
   - `evidence`：本轮实际执行并通过的门禁命令与结果计数（`complete` 态必填）
   - `nextSteps`：下一轮待处理的精确模块目录清单（`continue` 态必填，`complete` 态为空）
   - `missingSymbols` / `blocker`：缺失上游接缝符号或具体阻碍代码定位（`blocked*` 态必填）
3. **每轮确定性门禁把关**：主控在每轮交接后独立运行对应作用域门禁（`make arch-static` / `make gate-auto` / `make doccheck` 或前端 `test:arch` / `typecheck` / `build`）确认绿灯并把单行验证结论写入 `.agents/scratch/notebook.md`，再进入下一轮；任一轮门禁未过则当轮止血修复，不把隐患带入下一波次。
