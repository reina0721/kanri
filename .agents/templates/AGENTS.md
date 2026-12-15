# AGENTS.md — Kanri Engineering Constitution

本文件是检出目录本地生效的极简路标（由 `.agents/templates/AGENTS.md` 派生，根目录 `/AGENTS.md` 被 `.gitignore` 忽略）。

**零重复上下文分工**：本文件仅保留代码树无法直接推断的**系统硬边界、并发争用点与验证入口**。思考准则、领域大师判断、上线关卡与仓库操作流统一由运行时按 `.agents/skills/*/SKILL.md` 的 YAML `description` 自动发现并按需加载，不在本文件重复抄写流程。

## 零、独立思考、双档开关与破壁权

非琐碎任务以 `.agents/skills/autonomous-thinking-and-breakthrough/SKILL.md` 为顶层思维准则：

- **规则分级**：第一节为**系统真底线**（安全、权限、数据账本、依赖无环、停机排空）；其余目录分层、包装层、分支流与静态守卫均为**带前提的工程手段**。
- **全仓统一双档开关**（其余技能继承此切换，不再重复展开）：
  - **日常补功能档**：增量交付或缺陷修复时，尊重当前仓库契约与门禁，不混入第二套野生写法。
  - **破壁重构 / 新立项档**：架构体检、模块瘦身或新能力立项时，严禁把「在臃肿旧架子里糊胶水跑绿门禁」冒充完成——凡旧包装或过时守卫阻碍更轻巧干净的解法且不伤产品承诺，直接突破并同步清理该过时守卫。

## 一、系统硬边界（不可退让底线）

1. **Linux 唯一本地运行环境**：
   - `backend/`、`web/`、`console/`、`cli/` 与 `dev-scaffold/` 的构建、测试、调试与实时热重载联调一律在 Linux 环境执行（原生 Linux、WSL、`.devcontainer/` 或 `dev-scaffold/` 容器），严禁在 Windows 宿主机直接运行项目进程；仅 `desktop-win/` 涉及 Win32/Wails 原生二进制编译与系统 API 测试时面向 Windows。
2. **后端三模块单向依赖与单叶自治**：
   - `backend/kernel`（纯标准库）← `backend/contracts`（仅标准库 + `kernel`）← `backend`（组合 `system`、`platform`、`domains`、`integrations`、`assemble` 与 `catalog/*`），零反向依赖。
   - 扩展叶之间禁止直接 `import` 彼此包（含测试）；跨叶协作由消费叶就地声明最小窄接口，经 `extcatalog generate` 静态绑定；禁止包级 `init()` 自注册、可变全局单例或 `context.WithValue` 传业务依赖；`extension.go` 薄入口注册期零 I/O、零读配置、零起协程；停机严格遵循**先停新准入 → 等在途排空 → 逆序释放资源**。
3. **零配置多存储拓扑与禁跨叶共享事务**：
   - 业务与平台层零数据库/中间件驱动依赖，持久化结构体统一使用 `ds:"..."` 标签；空配置默认通过 `<dataDir>/topology.json`（Schema v2）拉起 3 份纯 Go WAL SQLite（`config.db`、`data.db`、`audit.db`，`jobs` 默认复用 `data.db`），支持在线热切至 PostgreSQL / MongoDB / Redis / S3 / NATS。
   - 严禁跨扩展叶共享底层数据库事务；跨叶一致性通过单叶本地事务 + 发件箱或幂等补偿实现。
4. **多工作区契约边界**：
   - `backend/extensions/catalog/serverfull/openapi.generated.json` 是 `web/`（React 19 + Vite，另含 `site-config:generate`）与 `console/`（React 19 + Vite）的唯一 OpenAPI 类型真源，严禁手抄后端 DTO；`desktop-win/`（Go + Wails v3 + React 19 + SQLite WAL）与 `cli/`（Go Cobra）消费同一套 REST / WS / SSE 契约；`dev-scaffold/` 专职 Linux 容器化实时热重载联调，与 `deploy/` 生产镜像物理隔离。
   - 功能清单按 `backend` / `web` / `console` / `desktop-win` 四端物理分卷于 `backend/docs/plans/*-features-*.md`，单次仅推进被勾选端。

## 二、全局争用热点与四层 Skill 体系

- **并发争用热点**：`backend/{kernel,contracts,go.mod}`、`backend/extensions/{assemble,catalog}`、`backend/docs/specs/surface-lock.json`、`backend/tests/compat/*`、`backend/.cache/`（各 Worktree 独立持有 `.cache/go.work`）。生成文件冲突一律丢弃冲突块重跑生成器；多会话写冲突时加载 `kanri-workspace-coordination`。
- **四层按需加载 `.agents/skills/` 家族**（运行时自动发现）：
  - **通用第一性原理内核**：`autonomous-thinking-and-breakthrough`、`architect-design-mindset`、`api-contract-and-usage-design`、`context-ripple-and-sync`、`technical-writing-and-hygiene`、`meta-skill-distiller`；
  - **工程与设计大师大脑（`master-*`）**：单体与 React/TanStack 契约直连（DHH/Linsley）、Go 语言（Pike/Cox）、系统与守护进程（Hashimoto/Fitzpatrick）、数据结构与账本（Kleppmann/Ousterhout）、产品视觉与信息架构（Karri/Jobs）、微交互物理与无障碍（Rauno/Emil）；
  - **全周期生产关卡（`lifecycle-*`）**：立项削枝、红绿 TDD 与真机对抗 QA、安全攻防与媒体/SSRF 沙箱、容量与成本精算、公网部署与 CDN/代理防串号、SRE 降级与五分钟止血；
  - **Kanri 仓库专属工作流（`kanri-*`）**：工作区协同与扇出、后端微内核架构与扩展叶、精准门禁与工具治理、契约表面锁与四端清单交付、微内核审查与抗抖动测试、测量卡性能优化与复盘。

## 三、分层验证命令（默认在 Linux 环境执行）

### 后端（在 `backend/` 下执行）

| 适用变更面 | 命令 |
|---|---|
| 新检出或切换工作树预热 | `make prepare` |
| 单叶秒级回归 | `./tools/go --fast test -count=1 ./extensions/domains/<group>/<leaf>/...` |
| 导入边界、薄入口、命令存活与测试卫生 | `make arch-static`（或 `make test-l1`） |
| 按 SPI 依赖图跑受影响闭包 | `make gate-auto`（仅预览：`./tools/go --fast run ./tools/testgate -tier=auto -plan-only`） |
| 路由、OpenAPI、配置键、存储槽位、`ds:` 字段或 `.md` | `make surface-check` 与 `make doccheck` |
| 本地 MongoDB 8.0 测试副本集与 L3 终验 | `make dev-db-up` → `make verify` / `make race` → `make dev-db-down` |

### 前端、开发脚手架、桌面端与 CLI

| 工作区 | 验证命令 |
|---|---|
| **`dev-scaffold/`** | `docker compose --profile full config --quiet`、`docker compose up --watch` |
| **`web/`** | `pnpm run api:check`、`pnpm run site-config:check`、`pnpm run lint`、`pnpm run test`、`pnpm run build` |
| **`console/`** | `pnpm run api:check`、`pnpm run lint`、`pnpm run knip`、`pnpm run test`、`pnpm run build` |
| **`desktop-win/`** | Linux 可跑前端：`cd desktop-win/frontend && pnpm run lint && pnpm run test && pnpm run build`；Win32/Wails 需 Windows：`cd desktop-win && CGO_ENABLED=0 go test -count=1 ./...` |
| **`cli/`** | `CGO_ENABLED=0 go test -count=1 ./...` |
