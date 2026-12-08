---
name: dokidoki-tooling-governance
description: >-
  Use when adding, modifying, renaming, or retiring build tasks, CLI tools under backend/tools/,
  deliverable commands under backend/cmd/, Makefile targets, container dev configs, or CLI invocations
  documented across skills and Markdown docs in dokidoki.
---

# DokiDoki 工程工具收口与命令存活治理工作流

防止脚本在仓库各处散落失控，并确保架构重构或工具参数变更时，所有文档与 Skill 中的命令始终与真实代码 100% 同步存活。

## 1. 单一物理入口与零野生脚本原则

1. **全仓唯一执行入口**：
   - 日常构建、测试、代码生成、门禁与本地开发数据库编排统一通过 `backend/Makefile`（`make <target>`）与唯一 POSIX 引导脚本 [`backend/tools/go`](../../../backend/tools/go) 执行；
   - 底层编排与环境隔离逻辑集中封装在纯 Go 包 [`backend/tools/devgo`](../../../backend/tools/devgo/README.md) 中，随 `make vet` 一并接受 Go 编译器静态检查。
2. **禁止新增散落脚本**：
   - 严禁在仓库任意目录新增 `.ps1`、`.cmd`、`.bat`、`.vbs`、`.py` 或散落的 `.sh` 包装脚本；
   - 新增工程能力（如专项检查器、代码生成器、灾备演练或数据巡检辅助）一律实现为 `backend/tools/<name>` 下的强类型 Go 包或 `tools/devgo` 子命令；若需暴露为标准研发动作，同步登记至 `backend/Makefile` 的 `TARGETS` 与 `backend/tools/devgo/tasks.go` 的 `CanonicalTasks()`。

## 2. 重构与工具变更的命令存活闭环

每当执行以下任一变更时：
- 新增、重命名或删除 `backend/tools/<pkg>` 工具包或 `backend/cmd/<name>` 进程目录；
- 修改 `backend/Makefile` 目标名或 `tools/devgo` 子命令；
- 增删或重命名 `backend/tools/*` 中的子命令字面量或 `flag.*` 参数名。

必须在同一提交内执行静态命令存活门禁：

```sh
./tools/go --fast test -count=1 -v ./tests/arch -run TestToolingAndCommandLiveness
```

该守卫通过 `go/parser` 实时提取全部工具包的真实 AST 子命令与 `flag` 声明，反向扫描 `README.md`、`backend/**/*.md`、`.agents/templates/AGENTS.md` 及 `.agents/skills/**/*.md` 中的每一条 `make` 与 `./tools/go` 调用。凡报错指出的失效命令或过期参数，必须在同一提交内全部刷新变绿，严禁留下失效指令误导后续研发与 Agent 调用。
