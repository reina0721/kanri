---
name: kanri-scoped-gates
description: >-
  Use before committing, pushing, rebasing, or claiming verification passes on a Kanri
  branch, and immediately after cascading stack syncs, to select the smallest sufficient
  tests and static checks for the actual diff across backend, web, console, desktop-win,
  cli, and dev-scaffold.
---

# Kanri 增量精准门禁工作流

每次提交或收口前选择与本次真实变更面精确匹配的最小充分验证命令，既防止漏检，也省去局部改动时盲跑重型外部数据库测试的无谓等待。

## 1. 计算已验证基准线上的精确变更面

在 `backend/` 下指定真实上游基准分支或 commit，生成静态 SPI 影响面计划：

```sh
git status --short --branch
./tools/go --fast run ./tools/testgate -tier=auto -plan-only -git-base <verified-base-ref>
```

输出的 `ImpactPlan` JSON 会给出（配合 [context-ripple-and-sync](../context-ripple-and-sync/SKILL.md) 核查关联契约与文档涟漪）：
- `class`：`none` | `class-1`（纯叶子内部自治）| `class-2`（跨叶被动插槽或多选集）| `class-3`（向其他叶提供能力）| `base-l3`（触碰微内核/共享契约/平台底座）
- `changedLeaves` 与反向传播算出的传递消费叶 `downstreamLeaves`
- `affectedProfiles`、`needOpenAPICheck` 与最小测试包集合 `unitTestPkgs`

## 2. 按耦合等级与工作区选择验证命令

| 变更面 / `ImpactClass` | 最小充分验证命令（默认在 Linux 环境对应目录执行） |
|---|---|
| **仅 `.md` 文档、Skill、`project_plan/` 或注释**（`none`） | `backend/`: `make doccheck` + `git diff --check` |
| **单叶内部改动**（`class-1`） | `backend/`: `make gate-auto`（自动校验受影响选集、OpenAPI 1:1 对齐、`arch-static` 与本叶单测） |
| **跨插槽 / 提供者叶改动**（`class-2` / `class-3`） | `backend/`: `make gate-auto`；若触碰 MongoDB 查询/索引/事务且测试副本集就绪，加跑 `./tools/go --fast run ./tools/testgate -tier=auto -with-mongo` |
| **路由、OpenAPI、配置键、存储槽位或 `ds:` 持久化字段** | 在上述基础上运行 `make surface-check`（并在消费该契约的前端工作区校验派生类型） |
| **共享底座或主干收官**（`base-l3`） | `backend/`: 三模块 `make vet` + `make test-l1` + `make doccheck`；外置测试库就绪时运行完整 `make verify` 与 `make race` |
| **`web/` 知识工作区改动** | `pnpm run api:check`、`pnpm run site-config:check`、`pnpm run lint`、`pnpm run test`、`pnpm run build` |
| **`console/` 管理控制台改动** | `pnpm run api:check`、`pnpm run lint`、`pnpm run knip`、`pnpm run test`、`pnpm run build` |
| **`desktop-win/` 桌面同步端改动** | `desktop-win/frontend`: `pnpm run lint && pnpm run test && pnpm run build`；Win32/Wails 与 Go 同步引擎（Windows 环境）: `CGO_ENABLED=0 go test -count=1 ./...` |
| **`cli/` 命令行工具改动** | `cli`: `CGO_ENABLED=0 go test -count=1 ./...` |
| **`dev-scaffold/` 容器脚手架改动** | `dev-scaffold`: `docker compose --profile full config --quiet`；变更镜像或监听规则后运行 `docker compose up --watch` 验活 |

## 3. 执行节奏与历史改写后的复验（Post-Sync Validation）

- **避免重复空转**：同一代码树状态下已经跑通的门禁，无需在紧接着执行 `git commit` 前机械重跑第二遍。
- **级联变基后重新核验**：堆叠分支执行 `rebase` 或合入前移后的上游基线后，旧提交上的通过记录不再反映最新代码树状态，需对每个改写分支重跑 `./tools/go --fast run ./tools/testgate -tier=auto -git-base <new-parent-ref>`。
- **如实交代验证范围**：只报告本次亲手执行过的命令与真实结果计数；因当前环境未启动外置 MongoDB 副本集、PostgreSQL 或缺少原生 Windows/C 编译器而未跑的套件，坦诚说明待对应环境或 CI 补验。
