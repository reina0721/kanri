---
name: dokidoki-seam-refactor
description: Use when refactoring dokidoki architecture (kernel, contracts, assemble, system, platform, or provider leaf APIs), splitting or moving packages, or coordinating concurrent refactoring tasks. Enforces seam-first commits, negative-control architecture guards, behavior-preserving moves, and layered stacking.
---

# DokiDoki 架构重构与拆包演进工作流

架构重构具有横向波及面大、易引发语义冲突的特征。执行任何底座或跨包重构时遵守本工作流。

## 1. 先判定「内部重构」还是「契约演进」

动工前明确本次重构是否改变跨模块/跨叶公开契约（`backend/contracts/*`、`backend/extensions/assemble/*`、叶级 `extension.json` 能力签名或提供者 `api/`）：

- **纯内部重构（公开签名零变化）**：
  - 在 `taskcoord` 登记时将 `backend/contracts`（或本叶 `api/`、`extension.json`）加入 `-frozen`，向其他并发扩展任务承诺契约稳定，允许完全并行推进。
- **契约演进重构（需修改协议或能力边界）**：
  - **契约先行（Seam-First）**：先在底层分支 `stack-0-seam` 只提交新接口定义、能力版本声明、最小空桩或兼容桥，确保三模块 `vet` 通过；
  - 运行 `taskcoord update -id <seam-id> -rev <n> -status checkpoint`，使并发的扩展开发任务或下游重构任务能立即从 `stack-0-seam` 拉出堆叠分支并行编码，无需苦等底层全量实现完工。

## 2. 守卫先行与「负向对照（Negative Control）」铁律

凡是引入新的模块边界、淘汰旧调用方式或收紧生命周期约束：

1. 先在 `backend/tests/arch/` 编写或收紧静态 AST / 闭包守卫测试；
2. **执行负向对照**：在未迁移的存量代码（或临时构造的违规样本）上实跑 `make arch-static`，亲眼确认新守卫报出预期违规位置与修复提示；
3. 严禁提交从未在违规输入上失败过的“常绿假守卫”。若历史存量分批清退，使用精确的 `testdata/*_baseline.json` 锁死存量上限（只许递减、严禁新增）。

## 3. 搬运与改语义严格分刀（Migrations Preserve Behavior）

- 目录迁移、文件拆分或符号重命名必须保持对外可观测行为全等：HTTP 状态码、双轨错误码、Cookie 副作用、持久化字段（`ds`/`json`）、日志与事务边界逐项一致。
- **禁止顺手夹带**：重构搬运途中发现的存量业务 bug，**严禁**混在搬运提交里静默改掉；先原样完成等价搬运并过检，再另开独立提交（附独立回归测试）修复该 bug，确保 `git bisect` 与评审清晰可追溯。

## 4. 多任务同时重构时的三条硬约束

1. **垂直异域重构**（如分别重构 `system/auditstore` 内部与 `domains/video/videos` 内部）：各自锁死 `frozenScopes: backend/contracts,backend/kernel`，在独立 Worktree 并行推进。
2. **同链上下游重构**（如同时重构 `kernel` 生命周期与 `assemble` 装配器）：严禁从同一旧 `main` 双分叉（会导致状态机与资源释放序产生无文本冲突的语义死锁）；必须按 `kernel <- contracts <- assemble <- system/platform <- domains` 建立堆叠分支链，参见 [dokidoki-stacked-integration](../dokidoki-stacked-integration/SKILL.md)。
3. **全仓横切重构**（需遍历修改多个 `domains/*` 叶）：同一时间全仓只允许一个活跃横切重构写分支，采用 [dokidoki-domain-fanout](../dokidoki-domain-fanout/SKILL.md) 单主控分片扇出；第二个横切主题必须先保持 `-mode survey` 只读方案态，待前一横切合入后再实施。

## 5. 最小验证闭环

实施期使用 [dokidoki-scoped-gates](../dokidoki-scoped-gates/SKILL.md) 跑增量检查；若触碰了 `BaseL3` 共享底座（`kernel/`、`contracts/`、`assemble/`、`system/`、`platform/`），合流前必须补齐三模块 `vet`、独立消费实验与 L3 `verify`。
