---
name: kanri-seam-refactor
description: >-
  Use when refactoring Kanri architecture (kernel, contracts, assemble, system, platform,
  provider leaf APIs, or frontend workspace layers), splitting or moving packages, or
  coordinating concurrent refactoring tasks with seam-first commits and negative-control
  architecture guards.
---

# Kanri 架构重构与拆包演进工作流

底座与跨包重构波及面广，按接缝分流与自动化守卫先行的方式推进可消除无文本冲突的语义死锁。

## 1. 先区分「内部重构」与「契约演进」

动工前厘清本次重构是否改变跨模块或跨叶公开契约（`backend/contracts/*`、`backend/extensions/assemble/*`、叶级 `extension.json` 能力签名，或前端共享 SDK / 设计系统公开导出面）：

- **纯内部重构（公开签名零变化）**：
  - 在 `taskcoord` 登记时将 `backend/contracts`（或本叶 `extension.json`）加入 `-frozen`，向其他并发扩展任务承诺契约稳定，双方可并行推进。
- **契约演进重构（需修改协议或能力边界）**：
  - **接缝先行（Seam-First）**：先在底层分支 `stack-0-seam` 提交新接口定义、能力版本声明、最小桩或兼容桥，确保三模块 `make vet` 通过；
  - 运行 `./tools/go --fast run ./tools/taskcoord update -id <seam-id> -rev <n> -status checkpoint`，使下游扩展或消费端能立即从 `stack-0-seam` 拉出堆叠分支并行编码。

## 2. 自动化守卫先行与负向对照（Negative Control）

每当确立新的模块边界、清退旧调用方式或收紧生命周期约束：

1. 先在 `backend/tests/arch/`（或前端工作区 `tests/arch/`）编写或收紧静态 AST / 依赖闭包守卫测试；
2. **验证负向对照**：在尚未迁移的存量代码（或临时构造的违规样本）上实跑守卫，亲眼确认新守卫准确指出违规位置与目标迁移路径，避免提交从未在违规输入上变红的无效守卫；
3. 若历史存量分批清退，用精确的 `testdata/*_baseline.json` 锁住存量上限（单调递减、不增新债）。

## 3. 纯物理拆包与架构重塑的分界

- **纯物理拆包或移目录提交**：当提交目标仅为等价调整目录结构时，保持 HTTP 状态码、错误码、Cookie、`ds:` 字段与副作用一致以便 `git bisect` 定位；顺带发现的独立业务缺陷另开独立提交（附回归测试）修复。
- **架构重塑与体验除旧**：当任务目标正是重塑拧巴的历史实现、清退冗余双轨包装或消除结构性债台时，不拿“保持旧实现不动”充当保留历史坏味道的借口，果断用清爽的一手结构替代补丁堆叠。

## 4. 多任务并发重构的协同次序

1. **垂直异域重构**（如分别拆分 `domains/library/spaces` 内部子包与 `domains/site/runtimeconfig` 内部子包）：各自锁住 `frozenScopes: backend/contracts,backend/kernel`，在独立 Worktree 并行推进。
2. **同链上下游重构**（如同时演进 `kernel` 生命周期与 `assemble` 装配器）：不从同一旧 `main` 双分叉，沿 `kernel <- contracts <- assemble <- system/platform <- domains` 建立单向堆叠链，详见 [kanri-stacked-integration](../kanri-stacked-integration/SKILL.md)。
3. **全仓横切多叶重构**（需遍历修改多个 `domains/*` 叶或多个前端特性域）：同一时间保持单一活跃横切写分支，采用 [kanri-domain-fanout](../kanri-domain-fanout/SKILL.md) 单主控分片扇出；另一横切主题先以 `-mode survey` 产出设计方案，待前一横切合入后再实施。

## 5. 上下文涟漪同步与底座验证闭环

实施期结合 [context-ripple-and-sync](../context-ripple-and-sync/SKILL.md) 与 [kanri-scoped-gates](../kanri-scoped-gates/SKILL.md) 同步刷新受波及的公开契约、就近 `README.md` 与架构规范；触碰 `BaseL3` 共享底座（`kernel/`、`contracts/`、`assemble/`、`system/`、`platform/`）合流前，补齐三模块 `make vet`、`make test-l1`、`make doccheck` 与全量 `make verify`。
