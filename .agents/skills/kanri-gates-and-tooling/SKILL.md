---
name: kanri-gates-and-tooling
description: >-
  Use in Kanri before committing, pushing, or after cascading rebases to pick the smallest
  sufficient verification commands via testgate, and whenever adding, modifying, or retiring
  backend/Makefile targets, backend/tools/* packages, backend/cmd/* deliverables, or CLI
  commands documented across repository Markdown files.
---

# Kanri 精准分层门禁与工具命令存活治理工作流

按真实变更面选择最小充分验证证据，同时确保全仓工具入口收口且所有文档命令 100% 存活。

## 一、计算后端变更影响面与分层选门禁

在 `backend/` 下相对上游基准计算静态 SPI 影响计划：

```sh
git status --short --branch
./tools/go --fast run ./tools/testgate -tier=auto -plan-only -git-base <verified-base-ref>
```

结合 `ImpactPlan` 的 `class` 与 [context-ripple-and-sync](../context-ripple-and-sync/SKILL.md) 选择最小必跑命令：

| 变更面 / `ImpactClass` | 必跑最小验证命令 |
|---|---|
| 仅 `.md` 文档、Skill 或注释（`none`） | `backend/`: `make doccheck` + `git diff --check` |
| 单叶内部改动（`class-1`） | `backend/`: `make gate-auto` |
| 跨插槽 / 提供者叶（`class-2` / `class-3`） | `backend/`: `make gate-auto`；触碰 MongoDB 查询/索引/事务且配好副本集时加跑 `./tools/go --fast run ./tools/testgate -tier=auto -with-mongo` |
| 路由、OpenAPI、配置键、存储槽位或 `ds:` 字段 | 在上述基础上必跑 `make surface-check` |
| 共享底座或主干收官（`base-l3`） | `backend/`: `make vet` + `make test-l1`；合流前在测试库下跑 `make verify`、`make race` 与 `make doccheck` |
| **`dev-scaffold/`** 变更 | `dev-scaffold`: `docker compose --profile full config --quiet`；变更镜像或监控规则后实跑 `docker compose up --watch` 验活 |
| **`web/`** 变更 | `pnpm run api:check`、`pnpm run site-config:check`、`pnpm run lint`、`pnpm run test`、`pnpm run build` |
| **`console/`** 变更 | `pnpm run api:check`、`pnpm run lint`、`pnpm run knip`、`pnpm run test`、`pnpm run build` |
| **`desktop-win/`** 变更 | `desktop-win/frontend`: `pnpm run lint && pnpm run test && pnpm run build`；`desktop-win`（Win32/Wails 需 Windows）: `CGO_ENABLED=0 go test -count=1 ./...` |
| **`cli/`** 变更 | `cli`: `CGO_ENABLED=0 go test -count=1 ./...` |

### 执行与复验纪律

- **不重复空转**：同一代码树已通过的检查，不因紧接着提交/推送而机械重跑第二遍。
- **级联变基后必复验**：历史改写或上游基线前移后，旧 commit OID 上的通过记录作废，须对每个改写分支重跑 `testgate -tier=auto -git-base <new-parent-ref>`。
- **诚实汇报**：只汇报本次实跑命令与真实输出；缺外部副本集、PostgreSQL 或 Windows/CGO 环境而未跑的项明确注明待 CI 补验。

## 二、工具单一入口与 AST 命令存活门禁

1. **单一执行入口与零散落脚本**：
   - 后端构建、测试、生成、门禁与本地测试库统一归口 `backend/Makefile` 与唯一 POSIX 引导脚本 [backend/tools/go](../../../backend/tools/go)，底层由纯 Go 包 [backend/tools/devgo](../../../backend/tools/devgo/README.md) 驱动。
   - 严禁在仓库新增 `.ps1`、`.cmd`、`.bat`、`.vbs`、`.py` 或散落 `.sh` 脚本；新工程辅助能力一律写成 `backend/tools/<name>` 强类型 Go 包或 `tools/devgo` 子命令，并在 `backend/Makefile` 的 `TARGETS` 与 `backend/tools/devgo/tasks.go` 的 `CanonicalTasks()` 保持 1:1 登记。
2. **工具变更同步验活**：每当增删或改名 `backend/tools/*`、`backend/cmd/*`、`Makefile` 目标或工具子命令/参数，在同一提交内实跑静态 AST 存活守卫并刷新全部过期文档命令：
   ```sh
   ./tools/go --fast test -count=1 -v ./tests/arch -run TestToolingAndCommandLiveness
   ```
