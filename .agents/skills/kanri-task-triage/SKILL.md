---
name: kanri-task-triage
description: >-
  Use at the start of any multi-file coding, architecture refactoring, or extension
  development task in Kanri, or whenever multiple conversations/agents work concurrently
  on the repository, to classify coupling, detect physical or SPI-graph conflicts via
  taskcoord, allocate an isolated Git worktree when needed, and choose between orthogonal
  parallel branches, seam-first stacked branches, single-coordinator fanout, or read-only
  survey deferral.
---

# Kanri 多任务定级与物理隔离启动工作流

在修改源码文件前先理清当前工作树状态与跨会话写域边界，避免多个会话共享可变工作树或发生隐性契约踩踏。工具说明见 [taskcoord README](../../../backend/tools/taskcoord/README.md)，仓库级工程边界见 [根级 AGENTS.md](../../../AGENTS.md)。

## 1. 盘点当前工作树与活跃任务板

在 `backend/` 下检查当前检出状态与跨工作树共享任务板（`$GIT_COMMON_DIR/agent-tasks/board.json`）：

```sh
git status --short --branch
./tools/go --fast run ./tools/taskcoord list
```

- **单会话原地推进并保护在途上下文**：当 `taskcoord list` 没有其他并发 `in_progress` 冲突任务、且用户正在当前主检出工作区推进或联调（包含同脉络未提交改动）时，直接在当前主检出工作区原地实施并完整保留既有未提交改动；若从旧 `HEAD` 机械另开 `.agents/worktrees/<id>`，会丢失在途上下文并造成用户本地热重载预览毫无反应。
- **按真实并发冲突做物理隔离**：当存在另一并发活跃会话占用重叠写域或未冻结 SPI 契约（`taskcoord check` 提示冲突），或任务明确要求独立堆叠分支开发时，不混改或回退他人文件，通过 `taskcoord worktree create` 开辟独立工作树。

## 2. 运行物理路径与 SPI 拓扑双重预检

根据本次任务意图（`refactor`、`extension` 或只读勘察 `survey`）与预计触碰的路径前缀，执行冲突预检：

```sh
./tools/go --fast run ./tools/taskcoord check \
  -id <kebab-task-id> \
  -mode <refactor|extension|survey> \
  -write <repo-relative-paths> \
  -frozen <optional-frozen-paths>
```

根据返回的 `recommendedStrategy` 与 `findings` 按以下四条路径分流：

| 预检结果 / 场景 | 执行策略 | 协同加载的 Skill |
|---|---|---|
| `orthogonal-parallel`（重构内部实现并冻结 `backend/contracts`，另一任务写独立扩展叶或异域内部） | 各自从 `main` 创建独立并行 Worktree，互不阻塞 | 重构读 [kanri-seam-refactor](../kanri-seam-refactor/SKILL.md)；扩展读 [kanri-leaf-extension](../kanri-leaf-extension/SKILL.md) |
| `seam-first-stacked`（报 `SPI_SEAM_COLLISION`：重构触碰未冻结的 `contracts`/`assemble` 或提供者公开能力，而另一任务开发其消费叶） | 先抽出极薄契约分支 `stack-0-seam` 并更新为 `checkpoint`，下游用 `-depends <seam-id>` 建立堆叠分支 | [kanri-seam-refactor](../kanri-seam-refactor/SKILL.md) 与 [kanri-stacked-integration](../kanri-stacked-integration/SKILL.md) |
| `stacked-branches`（上下游同链重构，如先改 `kernel` 再改 `contracts`/`assemble`） | 沿 `kernel -> contracts -> assemble -> system/platform -> domains` 建立单向堆叠链，避免同源双分叉导致状态机语义失配 | [kanri-stacked-integration](../kanri-stacked-integration/SKILL.md) |
| `single-coordinator-fanout-or-survey-deferral`（报 `DUAL_HORIZONTAL_REFACTOR`：两个重构都要横扫多叶） | 同目标合并为单主控扇出；异目标将后一任务设为 `-mode survey` 产出方案，待前序落地后再实施 | [kanri-domain-fanout](../kanri-domain-fanout/SKILL.md) |

## 3. 原子创建隔离 Worktree 并登记写域

```sh
./tools/go --fast run ./tools/taskcoord worktree create \
  -id <kebab-task-id> \
  -from <verified-base-ref> \
  -mode <refactor|extension|survey> \
  -write <repo-relative-paths> \
  -frozen <optional-frozen-paths>
```

该命令自动完成四步准备：
1. 在 `.agents/worktrees/<id>` 检出独立分支（随 Git 直接检出并自动激活根级 `AGENTS.md` 与各子工作区 `*/AGENTS.md`），不混入未提交脏文件；
2. 开启 `git config rerere.enabled true`（不开启 `autoUpdate`，复用冲突解决后逐处核查语义再暂存）；
3. 校验工作树根级 `AGENTS.md` 为普通文件（若基线提交早于版本化跟踪则从主检出兜底同步）；
4. 在 `$GIT_COMMON_DIR/agent-tasks/board.json` 写入初始 `revision: 1` 记录。

进入新工作树的 `backend/` 后，运行 `make prepare` 生成工作树私有的 `.cache/go.work`。

## 4. 变更范围扩大时的动态复检与收尾

- 实施中途若需要扩大修改目录，先运行 `./tools/go --fast run ./tools/taskcoord update -id <id> -rev <curRev> -write <newScopes>` 并复跑 `./tools/go --fast run ./tools/taskcoord check -id <id>`。
- 合流完毕后运行 `./tools/go --fast run ./tools/taskcoord complete -id <id> -rev <curRev>` 与 `./tools/go --fast run ./tools/taskcoord worktree remove -id <id>` 回收工作树（分支与提交历史自动保留）。
