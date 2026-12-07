# taskcoord — 多任务工作树隔离与 SPI 拓扑协调器

`taskcoord` 管理跨对话并发任务的 Git Worktree 物理隔离、共享 `$GIT_COMMON_DIR/agent-tasks/board.json` CAS 任务板、检出本地 `AGENTS.md` 派生，以及基于微内核 SPI 能力依赖图的跨任务冲突预检。

## 命令

在 `backend/` 目录下运行：

```sh
# 初始化当前检出的本地 AGENTS.md
./tools/go --fast run ./tools/taskcoord init-agents

# 预检拟启动任务与当前活跃任务的物理路径及 SPI 契约冲突
./tools/go --fast run ./tools/taskcoord check -id ext-danmaku -mode extension -write backend/extensions/domains/video/danmaku

# 创建隔离 Worktree（启用 git rerere、派生本地 AGENTS.md 并登记任务板）
./tools/go --fast run ./tools/taskcoord worktree create -id ext-danmaku -mode extension -write backend/extensions/domains/video/danmaku

# 上游契约层提交就绪后，更新状态为 checkpoint 供下游堆叠分支（-depends）接入
./tools/go --fast run ./tools/taskcoord update -id arch-seam -rev 1 -mode refactor -status checkpoint -write backend/contracts

# 任务合流后标记完成并回收干净的 Worktree
./tools/go --fast run ./tools/taskcoord complete -id ext-danmaku -rev 1
./tools/go --fast run ./tools/taskcoord worktree remove -id ext-danmaku
```

## 冲突码与推荐策略

| 冲突码 | 级别 | 触发条件 | 推荐处置 |
|---|---|---|---|
| `FROZEN_VIOLATION` | `error` | 写入范围触碰了自身或其他活跃任务声明的 `frozenScopes` | 撤回越界修改，或改为堆叠前置分支 |
| `PATH_OVERLAP` | `error` | 两个无堆叠依赖的任务写入范围重叠 | 切分互不重叠 `writeScopes` 或建立 `-depends` 堆叠关系 |
| `SPI_SEAM_COLLISION` | `error` | 重构任务改动了未冻结的 `contracts`/`assemble` 或提供者公开边界，而另一任务正在修改其传递消费叶 | 先拆薄契约分支（`seam-first-stacked`），或若仅内部重构则在重构侧冻结 `backend/contracts` |
| `DUAL_HORIZONTAL_REFACTOR` | `error` | 两个独立重构任务同时横扫多个业务域叶 | 将后一任务切为 `-mode survey` 错峰实施，或合并为单主控扇出 |
| `HOTSPOT_CONTENTION` | `warning` | 同时触碰 `profile.json`、`catalog_gen.go`、`surface-lock.json` 或 `go.mod` | 生成与选集修改延后到合流期单点执行 |
