---
name: kanri-tooling-governance
description: >-
  Use when adding, modifying, renaming, or retiring build tasks, CLI tools under
  backend/tools/, deliverable commands under backend/cmd/, Makefile targets, deploy
  generators, container dev configs, or CLI invocations documented across skills and
  Markdown docs in Kanri.
---

# Kanri 工程工具收口与命令存活治理工作流

将工程脚本收敛到强类型工具入口，并确保工具或目标演进时，全仓文档与 Skill 中的每一条命令与真实源码 AST 保持同步存活。

## 1. 单一物理入口与零野生脚本

1. **后端统一执行入口**：
   - 日常构建、测试、代码生成、架构门禁与本地测试数据库编排统一经 `backend/Makefile`（`make <target>`）与唯一 POSIX 引导入口 [`backend/tools/go`](../../../backend/tools/go) 驱动；
   - 底层任务编排与工作区环境隔离集中实现在纯 Go 包 [`backend/tools/devgo`](../../../backend/tools/devgo/README.md) 中，随 `make vet` 一并接受编译器类型检查（生产一键部署脚本由 `backend/tools/deploygen` 生成并校验）。
2. **克制零散脚本扩张**：
   - 不在仓库任意目录随手新增未纳管的平台特定包装脚本（受 `TestToolingAndCommandLiveness` 门禁检查）；
   - 新增工程能力（专项静态检查器、代码生成器、灾备恢复演练或表面对账）统一实现为 `backend/tools/<name>` 下的强类型 Go 包或 `tools/devgo` 子命令；若需暴露为标准研发目标，在 `backend/Makefile` 的 `TARGETS` 与 `backend/tools/devgo/tasks.go` 的 `CanonicalTasks()` 中保持 1:1 同步登记。

## 2. 工具与目标变更的 AST 命令存活闭环

每当执行以下任一变更时：
- 新增、重命名或退休 `backend/tools/<pkg>` 工具包或 `backend/cmd/<name>` 可交付进程目录；
- 修改 `backend/Makefile` 目标名或 `tools/devgo` 标准任务名；
- 增删或修改 `backend/tools/*` 中的子命令字面量或 `flag.*` 参数声明。

在同一变更周期内运行静态命令存活门禁：

```sh
./tools/go --fast test -count=1 -v ./tests/arch -run TestToolingAndCommandLiveness
```

该守卫通过 `go/parser` 实时提取全部工具包的真实 AST 子命令与 `flag` 声明，反向扫描全仓 Markdown 文档、`project_plan/`、根级与各工作区 `AGENTS.md` 及 `.agents/skills/**/*.md` 中的 `make` 与 `./tools/go` 调用，帮助在同一提交内将所有受影响的文档命令一并刷新到位。
