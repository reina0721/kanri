---
name: kanri-workspace-coordination
description: >-
  Use in Kanri when starting multi-file tasks with concurrent sessions, detecting
  physical or SPI-graph conflicts via taskcoord, allocating isolated Git worktrees,
  rebasing stacked branches, resolving generated-file conflicts, writing PR descriptions,
  or orchestrating parallel subagent fanout and fresh-context Ralph iterative rounds.
---

# Kanri 工作区协同、堆叠同步与多域扇出工作流

统一处理跨会话并发隔离、堆叠分支变基与大规模多叶扇出。工具参考见 [taskcoord README](../../../backend/tools/taskcoord/README.md)，常驻红线见 [AGENTS 母版](../../templates/AGENTS.md)。

## 一、盘点现状与冲突分流（严禁盲目逃逸主工作区）

在 `backend/` 下检查工作树与共享任务板（`$GIT_COMMON_DIR/agent-tasks/board.json`）：

```sh
git status --short --branch
./tools/go --fast run ./tools/taskcoord list
```

- **单会话原地推进**：若 `taskcoord list` 无并发 `in_progress` 冲突任务且用户在当前主工作区持续联调（含未提交改动），**直接在当前工作区原地推进并保留在途改动**，绝不机械从旧 `HEAD` 另开 Worktree 丢弃上下文。
- **并发冲突物理隔离**：仅当存在重叠写域/未冻结 SPI 冲突或需建堆叠分支时，运行物理路径 + SPI 拓扑双重预检并开辟隔离 Worktree：

```sh
./tools/go --fast run ./tools/taskcoord check \
  -id <kebab-task-id> -mode <refactor|extension|survey> \
  -write <repo-relative-paths> -frozen <optional-frozen-paths>

./tools/go --fast run ./tools/taskcoord worktree create \
  -id <kebab-task-id> -from <verified-base-ref> \
  -mode <refactor|extension|survey> \
  -write <repo-relative-paths> -frozen <optional-frozen-paths>
```

| 预检策略 | 执行方式 |
|---|---|
| `orthogonal-parallel` | 各自从 `main` 建独立 Worktree 并行推进（重构侧冻结 `backend/contracts`） |
| `seam-first-stacked` | 先抽 `stack-0-seam` 并标 `checkpoint`，下游用 `-depends <seam-id>` 建堆叠分支，详见 [kanri-backend-architecture](../kanri-backend-architecture/SKILL.md) |
| `stacked-branches` | 严沿 `kernel -> contracts -> assemble -> system/platform -> domains` 单向堆叠 |
| `single-coordinator-fanout-or-survey-deferral` | 同目标走下方单主控扇出；异目标将后一任务设为 `-mode survey` 只读方案态 |

进入新 Worktree 的 `backend/` 后执行 `make prepare` 生成私有 `.cache/go.work`。扩大修改目录须先 `taskcoord update -id <id> -rev <curRev> -write <newScopes>` 复检；合流后用 `taskcoord complete -id <id> -rev <curRev>` 与 `taskcoord worktree remove -id <id>` 回收。

## 二、堆叠变基、零手改解冲突与 PR 规范

1. **线性变基与租约保护**：启用 `git config rerere.enabled true`，自底向上逐层 `git rebase <updated-parent-branch>`；检查每一处 `rerere` 复用结果后再 `git add`；历史改写推送必带 `git push --force-with-lease=<branch>:<observed-remote-oid>`，严禁裸 `--force`。
2. **生成文件零手改解冲突**：`backend/extensions/catalog/*/catalog_gen.go` 与 `backend/docs/specs/surface-lock.json` 发生冲突时，先合并声明真源（`extension.json`、`openapi.yaml`、`profile.json` 与 Go 源码），再用基线覆盖冲突生成文件后重跑生成器与 [kanri-gates-and-tooling](../kanri-gates-and-tooling/SKILL.md)：
   ```sh
   ./tools/go run ./tools/extcatalog generate -profile serverfull
   ./tools/go --fast run ./tools/surfacecheck record
   make check
   ```
3. **回引入层返修**：堆叠下层引入的缺陷必须回下层 Worktree 修复并向上变基传播，严禁在顶层打补丁遮盖；委派给子 Agent 的返修须由主控独立验真。
4. **四节 PR 描述规范**（仅覆当前层增量）：`## Motivation`（一句话问题与议题）、`## Changes`（Interface/Surface、Behavior、按真实 diff 列模块职责与能力边并声明无反向环）、`## Testing`（变更场景矩阵 + 实跑命令摘要）、`## AI Usage`（拆解/设计/测试/实现/评审五阶段人机协作级别）。

## 三、多域分片扇出与长批次 `Ralph` 迭代

- **模式 A · 单主控 + 多 Subagent 扇出（2–8 个互不重叠子域）**：
  1. **Phase 0（Single Writer）**：主控先独自改完 `contracts/`、`assemble/` 与 `tests/arch/` 守卫；
  2. **Phase 1（Disjoint Fanout）**：按叶目录切分互不重叠 `writeScopes` 一次性并发派发，硬禁子 Agent 越界编辑、跑 `extcatalog generate` 或改 `go.mod`/`profile.json`/`catalog_gen.go`，仅允许跑本分片 `--fast test`；
  3. **Phase 2（Trust but Verify）**：主控亲自核查 `git status --short` / `git diff --stat`，统一运行 `extcatalog generate -profile serverfull`、`make arch-static` 与 `make gate-auto`。
- **模式 B · 全新上下文 `Ralph` 迭代（8+ 批次超长演进）**：
  - 每轮启动全新子 Agent，不继承对话历史，仅靠已提交代码状态 + 有界交接单（≤16 KB，含 `status: continue|complete|blocked`、`summary`、`evidence`、`nextSteps`、`blocker`）跨轮交接；主控每轮独立跑 `arch-static` / `gate-auto` 过检并提交检查点，变红即止。
