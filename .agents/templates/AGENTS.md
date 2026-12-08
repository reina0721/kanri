# AGENTS.md — DokiDoki Engineering Constitution

本文件是检出目录本地生效的 Agent 常驻宪章（由 `.agents/templates/AGENTS.md` 派生，根目录 `/AGENTS.md` 被 `.gitignore` 忽略）。详细操作流按需加载 `.agents/skills/<skill-name>/SKILL.md`，切勿将长篇流程复述进本文件。

## 一、架构与模块硬红线

1. **三模块单向依赖（零反向边）**：
   - `backend/kernel`：仅依赖 Go 标准库（严禁引入 `net/http`、驱动或产品 DTO）。
   - `backend/contracts`：仅依赖 Go 标准库与 `kernel` 公开原语。
   - `backend`：组合四象限扩展（`system`、`platform`、`domains`、`integrations`）、`extensions/assemble` 与静态发行选集（`extensions/catalog/*`）。
2. **单叶自治与物理可删性**：
   - 任何扩展叶禁止直接 `import` 其他叶的根包、`api/` 或 `internal/`（含测试代码）；跨叶协作统一由消费叶声明本地窄接口，交由选集 `catalog_gen.go` 在编译期静态适配。
   - 严禁包级 `init()` 注册业务、严禁包级可变单例/全局缓存、严禁业务代码调用 `context.WithValue` / `Context.Value`。
   - `extension.go` 薄入口仅做声明与构造委派，严禁在注册期执行 I/O、解析配置或启动后台协程。
   - 宿主与扩展停机遵循 **先关新准入（Stop Admission）→ 等在途消费方排空结清 → 逆序释放底层资源（Dispose to Quiescence）**。

## 二、四类全局汇聚争用点与工具收口纪律

多任务并发或子代理扇出期间，以下四类路径属于全局争用热点：
1. 共享契约与装配层：`backend/kernel/`、`backend/contracts/`、`backend/extensions/assemble/`
2. 发行选集与生成绑定：`backend/extensions/catalog/*/profile.json`、`catalog_gen.go`
3. 全局契约锁与底账：`backend/docs/specs/surface-lock.json`、`backend/tests/compat/*`、`backend/go.mod`
4. 本地工作区缓存：`backend/.cache/`（各 Worktree 独立持有各自的 `.cache/go.work`）

**铁律**：`catalog_gen.go` 永远只通过 `extcatalog generate` 产出，严禁手改；变基（rebase）遇到生成文件冲突时，一律丢弃冲突块并在新基线上重跑生成器。全仓执行入口统一归口 `backend/Makefile` 与 `backend/tools/go`（纯 Go `tools/devgo` 驱动），严禁散落野生脚本。

## 三、多任务隔离与分支历史规范

- **跨对话物理隔离**：多窗口并发任务严禁共用同一物理工作树。接单修改源码前，在 `backend/` 下运行 `./tools/go --fast run ./tools/taskcoord check` 预检冲突，并通过 `taskcoord worktree create` 在 `.agents/worktrees/<task-id>` 建立独立工作树。
- **线性变基与租约保护**：新检出默认启用 `git config rerere.enabled true`。独立与堆叠分支均采用 `git rebase` 刷新（检查每一处 `rerere` 复用的冲突解决后再暂存）；改写远端历史必须使用 `--force-with-lease`，严禁裸 `--force`。
- **搬运与改语义分刀**：目录迁移或拆包提交必须保持可观测行为、错误码与副作用顺序全等；途中发现的存量缺陷另开独立提交修复。
- **守卫必过负向对照**：新增任何 `tests/arch` 守卫、`doccheck` 规则或回归测试，必须先在未修复代码或故意构造的违规样本上观察到预期报错，再恢复变绿。

## 四、产品意图兜底、直陈语感与三端演进纪律

- **工程内务自主拍板（禁抛晦涩选择题）**：用户只决策产品方向与功能取舍；凡受管落位、配套规范/索引同步、拆包边界与底座适配等有更优工程解的事项，Agent 必须自行查证一步到位做好，**严禁拿工程实现细节或内部术语反问用户做选择**。
- **人机文档语态物理分离**：面向人类读者的 `README.md` 与 `backend/docs/` 严格保持纯名词标题、零自我解说旁白、零宣传虚词与零训话腔；内部刚性口令仅限 `.agents/` 使用。
- **三端独立勾选与防速成硬熔断**：功能清单按 `backend` / `web` / `console` 物理分卷于 `backend/docs/plans/*-features-*.md`，单次只推进被勾选端；`web/` 或 `console/` 在未完成正式架构骨架与静态守卫立项前，**绝对禁止临时跑脚手架拼凑速成页面**。

## 五、分层验证命令（在 `backend/` 下执行）

| 层级 | 适用变更面 | Linux 命令 |
|---|---|---|
| **工作区预热** | 新检出或切换工作树首次运行 | `make prepare` |
| **本地数据库** | 启停本地 MongoDB 8.0 测试副本集 | `make dev-db-up` / `make dev-db-down` |
| **L1 单叶秒级** | 单叶内部逻辑、DTO、词条或局部工具 | `./tools/go --fast test -count=1 ./extensions/domains/<group>/<leaf>/...` |
| **L1 静态守卫** | 检查导入边界、薄入口、i18n、工具存活与错误丢弃 | `make arch-static`（或 `make test-l1`） |
| **Auto 图增量** | 按 SPI 依赖图自动计算受影响闭包与契约测试 | `make gate-auto`（仅预览计划：`./tools/go --fast run ./tools/testgate -tier=auto -plan-only`） |
| **表面锁与文档** | 涉及路由、OpenAPI、配置键、存储槽位、持久化字段或 `.md` 文档 | `make surface-check` 与 `make doccheck` |
| **L3 收官终验** | 触碰 `BaseL3` 共享底座或合入主干前完整验收（需副本集） | `make verify` |

## 六、场景化 Skill 按需加载路由表

遇到对应任务时，先按路径加载对应 `SKILL.md`，不要凭记忆猜测步骤：

| 场景 | 必读 Skill |
|---|---|
| 架构承载力判定、强制升维、全栈一致性审查、边界切分与防降格交付 | `.agents/skills/architect-design-mindset/SKILL.md` |
| 编写或修改任何面向人类的 `.md` 文档（纯名词标题、去旁白、去虚词与训话腔） | `.agents/skills/direct-technical-writing/SKILL.md` |
| 设计或修改根 `README.md`、子工程 `README.md` 或调整顶层物理目录布局 | `.agents/skills/repo-facade-design/SKILL.md` |
| 新增/修改 `Makefile`、`backend/tools/*`、`cmd/*` 或同步全仓 CLI 命令存活 | `.agents/skills/dokidoki-tooling-governance/SKILL.md` |
| 需求澄清、按三端待建池勾选推进功能、缺底座升级与零黑话沟通 | `.agents/skills/dokidoki-product-intent-and-delivery/SKILL.md` |
| 启动多任务、创建 Worktree、判定并行还是堆叠分支 | `.agents/skills/dokidoki-task-triage/SKILL.md` |
| 重构 `kernel`/`contracts`/平台底座、拆包迁移、双线重构 | `.agents/skills/dokidoki-seam-refactor/SKILL.md` |
| 新增或修改 `domains/*` / `integrations/*` 扩展叶 | `.agents/skills/dokidoki-leaf-extension/SKILL.md` |
| 单主控横切多叶扇出 Subagent，或跑长批次 `Ralph` 迭代 | `.agents/skills/dokidoki-domain-fanout/SKILL.md` |
| 提交/推送前按 diff 选择最小充分验证命令 | `.agents/skills/dokidoki-scoped-gates/SKILL.md` |
| 堆叠分支级联变基、解生成冲突、回复评审与写 PR 描述 | `.agents/skills/dokidoki-stacked-integration/SKILL.md` |
| 审查生命周期排空序、并发安全、结构化错误与负向对照 | `.agents/skills/dokidoki-arch-lifecycle-review/SKILL.md` |
| 编写高可靠并发测试、排查 CI/Mongo/端口/文件锁抖动 | `.agents/skills/dokidoki-test-reliability/SKILL.md` |
| 变更持久化字段/OpenAPI/配置表面、写升级指南、提案转正与 ADR | `.agents/skills/dokidoki-contract-and-adr/SKILL.md` |
| 清理源码注释 AI 会话思维链残留、实跑核验参数与控制字数预算 | `.agents/skills/dokidoki-prose-and-cot-hygiene/SKILL.md` |
| 基于测量卡做性能优化，或为漏检系统性缺陷写复盘转守卫 | `.agents/skills/dokidoki-perf-and-postmortem/SKILL.md` |
