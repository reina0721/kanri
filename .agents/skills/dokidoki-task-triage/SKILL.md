---
name: dokidoki-task-triage
description: Use at the start of any multi-file coding, architecture refactoring, or extension development task in dokidoki, or whenever multiple conversations/agents work concurrently on the repository, to classify coupling, detect physical or SPI-graph conflicts via taskcoord, allocate an isolated Git worktree, and choose between orthogonal parallel branches, seam-first stacked branches, single-coordinator fanout, or read-only survey deferral.
---

# DokiDoki 多任务定级与物理隔离启动工作流

在修改任何源码文件之前执行本工作流，杜绝多个对话共享可变工作树或发生隐性契约踩踏。工具参考见 [taskcoord README](../../../backend/tools/taskcoord/README.md)，常驻红线见 [AGENTS 母版](../../templates/AGENTS.md)。

## 1. 盘点当前工作树与活跃任务板

在 `backend/` 下检查当前检出状态与跨工作树共享任务板（`$GIT_COMMON_DIR/agent-tasks/board.json`）：

```sh
git status --short --branch
./tools/go --fast run ./tools/taskcoord list
```

- 若主检出目录已有其他会话留下的未提交改动，**严禁**直接在主检出上混改或回退他人文件；一律通过 `taskcoord worktree create` 开辟独立工作树。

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

| 预检结果 / 场景 | 执行策略 | 下一步加载的 Skill |
|---|---|---|
| `orthogonal-parallel`（重构内部实现并冻结 `backend/contracts`，另一任务写独立扩展叶或异域内部） | 各自从 `main` 创建独立并行 Worktree，互不阻塞 | 重构读 [dokidoki-seam-refactor](../dokidoki-seam-refactor/SKILL.md)；扩展读 [dokidoki-leaf-extension](../dokidoki-leaf-extension/SKILL.md) |
| `seam-first-stacked`（报 `SPI_SEAM_COLLISION`：重构触碰未冻结的 `contracts`/`assemble` 或提供者 `api/`，而另一任务开发其消费叶） | 先抽出极薄契约分支 `stack-0-seam` 并标为 `checkpoint`，下游用 `-depends <seam-id>` 建立堆叠分支 | [dokidoki-seam-refactor](../dokidoki-seam-refactor/SKILL.md) 与 [dokidoki-stacked-integration](../dokidoki-stacked-integration/SKILL.md) |
| `stacked-branches`（上下游同链重构，如先改 `kernel` 再改 `contracts`/`assemble`） | 严格沿 `kernel -> contracts -> assemble -> domains` 建立单向堆叠链，严禁同源双分叉 | [dokidoki-stacked-integration](../dokidoki-stacked-integration/SKILL.md) |
| `single-coordinator-fanout-or-survey-deferral`（报 `DUAL_HORIZONTAL_REFACTOR`：两个重构都要横扫多叶） | 同目标合并为单主控扇出；异目标将后一任务设为 `-mode survey` 仅产出方案，待前序落地后再实施 | [dokidoki-domain-fanout](../dokidoki-domain-fanout/SKILL.md) |

## 3. 原子创建隔离 Worktree 并登记写域

```sh
./tools/go --fast run ./tools/taskcoord worktree create \
  -id <kebab-task-id> \
  -from <verified-base-ref> \
  -mode <refactor|extension|survey> \
  -write <repo-relative-paths> \
  -frozen <optional-frozen-paths>
```

该命令自动完成四件事：
1. 在 `.agents/worktrees/<id>` 检出独立分支，不复制未提交脏文件；
2. 开启 `git config rerere.enabled true`（不开启 `autoUpdate`，复用冲突解决后仍须人工/模型检查再暂存）；
3. 将主检出或母版的 `AGENTS.md` 以**普通文件**（非符号链接）复制到新工作树根目录；
4. 在 `$GIT_COMMON_DIR/agent-tasks/board.json` 写入初始 `revision: 1` 记录。

进入新工作树的 `backend/` 后，运行 `make prepare` 生成工作树私有的 `.cache/go.work`。

## 4. 变更范围扩大时的动态复检与收尾

- 若实施中途需要扩大修改目录，必须先运行 `taskcoord update -id <id> -rev <curRev> -write <newScopes>` 并复跑 `taskcoord check`。
- 合流完毕后运行 `taskcoord complete -id <id> -rev <curRev>` 与 `taskcoord worktree remove -id <id>` 回收工作树（分支与提交历史自动保留）。
