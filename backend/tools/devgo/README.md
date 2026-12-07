# `tools/devgo` — 统一构建与任务驱动器

`tools/devgo` 是零外部依赖的纯 Go 研发任务驱动包，统一承载 [`backend/Makefile`](../../Makefile) 与 [`backend/tools/go`](../go) 的全部执行逻辑，消除散落脚本与外部任务二进制下载依赖。

## 核心职责

- **原生二进制按架构缓存**：首次运行自动以 `GOWORK=off CGO_ENABLED=0` 编译至 `backend/.cache/tools/devgo-<os>-<arch>`，热启动耗时约 2–3 ms；源码变动时通过 `//go:embed` 自检无感重编。
- **工作区缓存收敛**：读取 [`tools/go.env`](../go.env) 将 `GOCACHE`、`GOMODCACHE`、`GOTMPDIR` 与 `go.work` 统一隔离在 `backend/.cache/`，不污染宿主机全局环境。
- **多级工具链探测**：按 `GO` 环境变量 → `PATH`（自动跳过 `tools/go` 自身）→ 当前/主工作树 `.cache/tools/go*` → 标准安装路径自动寻址 Go 工具链。
- **单点任务编排**：内置执行 `prepare`、`check`、`run`、`test`、`test-l1`、`arch-static`、`gate-auto`、`vet`、`verify`、`race`、`surface-check`、`coord-check`、`doccheck`、`dev-db-up`、`dev-db-down`、`release*` 及 `drill` 灾备恢复演练，并由 [`tooling_governance_test.go`](../../tests/arch/tooling_governance_test.go) 强制保障与 `Makefile` 及全仓文档命令 1:1 存活对齐。
