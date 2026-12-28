# AGENTS.md — Kanri 工程指南

本文件是仓库根目录版本化跟踪并自动激活的全局工程边界与验证入口路标。统一前端工作区细则见 [`frontend/AGENTS.md`](frontend/AGENTS.md)，管理控制台细则见 [`console/AGENTS.md`](console/AGENTS.md)，Windows 桌面同步端细则见 [`desktop-win/AGENTS.md`](desktop-win/AGENTS.md)。

**上下文分工（零重复）**：本文件仅陈述代码树无法直接推断的**当前仓库客观架构契约与验证命令**。通用推演认知、创作者团队心性、跨栈第一性原理、技术栈与赛道专项准则、生产交付关卡及本仓工具流，统一由运行时按 `.agents/skills/*/SKILL.md` 顶部的 `description` 按需激活，不在此处重复铺陈。

## 一、系统架构边界与运行因果

1. **Linux 统一开发验证环境（`desktop-win/` 原生层除外）**：
   - `backend/`、`frontend/`、`console/`、`cli/` 与 `dev-scaffold/` 的构建、测试、调试与热重载联调统一在 Linux 环境（原生 Linux、WSL、`.devcontainer/` 或 `dev-scaffold/` 容器）内执行，不在 Windows 宿主机直接启动服务端或 Web 构建进程，避免跨平台锁文件污染、路径大小写漂移与原生工具链差异；仅 `desktop-win/` 涉及 Win32 / CFAPI / Wails v3 原生编译与系统集成测试时在 Windows 环境执行。
2. **后端三模块单向依赖与单叶自治**：
   - `backend/kernel`（纯标准库）← `backend/contracts`（仅标准库 + `kernel`）← `backend`（组合 `system`、`platform`、`domains`、`integrations`、`assemble` 与 `catalog/*`），保持单向无环依赖。
   - 扩展叶之间不直接 `import` 彼此包（含测试）；跨叶协作由消费叶就地声明最小窄接口，经 `extcatalog generate` 静态具名绑定，避免包级 `init()` 隐式自注册、可变全局单例或 `context.WithValue` 暗传业务服务导致的生命周期耦合；`extension.go` 薄入口在注册期保持零 I/O、零读配置、零起协程；进程停机按**先停新请求准入 → 等待在途任务有界排空 → 逆序释放底层资源**顺序收敛。
3. **零配置多存储拓扑、引擎无关持久层与单叶事务边界**：
   - 业务与平台层不直接耦合具体数据库或中间件驱动，持久化结构体统一使用 `ds:"..."` 标签；空配置启动默认通过 `<dataDir>/topology.json`（Schema v2）建立物理隔离的纯 Go WAL SQLite（`config.db`、`data.db`、`audit.db`）、本地对象存储与内存缓存/总线，支持控制台 `/storage` 在线探测、无重启热切换及跨引擎迁移（PostgreSQL / MongoDB / Redis / S3 / NATS）。
   - 跨扩展叶默认不共享底层数据库事务，采用单叶本地事务配合持久领域事件发件箱（`domainevents.dispatcher@1`）或补偿 Saga 维持解耦（仅声明于 `TxPartners` 的同库伙伴域经 `WithinCoLocatedTx` 受控协作）。
4. **多工作区机器契约衔接、独立场域气质与专题规划**：
   - `backend/extensions/catalog/serverfull/openapi.generated.json`（及 `site-config` 生成契约）是 `frontend/`（`apps/web` 与 `apps/desktop-win`）、`console/`、`desktop-win/` 与 `cli/` 共享的 HTTP 接口结构真源；前端工作区基于机器契约自动生成强类型定义，省去易失步的手写影子 DTO；`dev-scaffold/` 专职容器化热重启联调，与 `deploy/` 生产交付镜像物理隔离。
   - 各客户端工作区仅通过机器接口契约衔接，内部架构与视觉交互体系按各自产品场域独立演进（`frontend/apps/web` 聚焦温润灵动的知识创作与多格式预览舞台，`console/` 聚焦干净利落的高密度治理工作台，`frontend/apps/desktop-win` 与 `desktop-win/` 聚焦轻量可靠的原生同步托盘）。
   - 四端功能清单按 `backend` / `web` / `console` / `desktop-win` 分卷维护于 `backend/docs/plans/*-features-*.md`；跨端或深水区大面积重构方案统一按多文档专题维护于 `project_plan/<topic>/`。

## 二、并发热点与 `.agents/skills/` 开放式认知体系

- **并发修改热点**：`backend/{kernel,contracts,go.mod}`、`backend/extensions/{assemble,catalog}`、`backend/docs/specs/surface-lock.json`、`backend/tests/compat/*`、`backend/.cache/`（各 Worktree 独立持有 `.cache/go.work`）、`frontend/packages/contracts-sdk/`、`frontend/apps/web/src/lib/api/`、`console/src/lib/`。多会话并发修改时加载 `kanri-task-triage`；机器生成文件出现冲突时直接采用基线覆盖后重跑对应生成器。
- **`.agents/skills/` 通用认知层与创作者心性层分工**（除 `kanri-*` 外均保持跨仓库可移植、零本仓路径耦合，分类与文件数随认知演进开放生长、不设死板上限）：
  - **跨领域通用认知与蒸馏底座**（保持跨团队客观通用，不混入个人偏好）：顶层推演、一手开源取经与火花捕获 `autonomous-thinking-and-breakthrough`、终局倒推、违和溯源、全链路受影响闭包与活体实跑走查 `systemic-deduction-and-walkthrough`、开放式认知定界与双盲验真 `meta-skill-distiller`、跨栈架构 `architect-design-mindset`、跨画风界面物理与人体工学 `frontend-design-mindset`、复合插槽与空间编排架构 `frontend-system-composition`、`api-contract-and-usage-design`、`context-ripple-and-sync`、`direct-technical-writing`、`repo-facade-design`；
  - **技术栈与系统层专项**（按已选语言、框架或工程层激活）：`master-go-pike-cox`、`master-systems-hashimoto-fitzpatrick`、`master-data-kleppmann-ousterhout`、`master-monolith-dhh-linsley`、`master-web-roe-harris`、`master-vue-evan-you`、`master-react-abramov-vercel`、`master-craft-rauno-emil`；
  - **通用生产交付关卡**：`lifecycle-wedge-and-scope`、`lifecycle-adversarial-qa`、`lifecycle-capacity-and-cost`、`lifecycle-security-and-antiabuse`、`lifecycle-ship-and-deploy`、`lifecycle-sre-and-antifragile`、`lifecycle-public-launch-readiness`；
  - **选配场域、垂直赛道与特定风格包**：高密度效率工作台 `master-design-karri-jobs`、消费级视觉世界与器物温度 `master-design-world-and-delight`、流媒体与实时同步 `master-media-realtime-streaming`、社区协作生态 `master-product-community-soul`、早期网络冷启动 `master-growth-pg-coldstart`，以及按工作区显式挂载的 `style-*` 特定流派包（如 `style-luminous-acrylic-expressive`）；
  - **创作者团队心性与协作偏好层（`creator-craft-ethos`）**：与客观通用技术解耦，专门承载团队为热爱死磕细节的内驱作品精神、主创级全权自治担当、守护作品灵气并果断重塑粗糙底层的审美共情，随协作新默契持续有机生长；
  - **本仓工作流适配层（`kanri-*` 13 项工作流）**：承载当前仓库专属工具链（`extcatalog`、`taskcoord`、`surfacecheck`、`testgate`、`doccheck`、`deploygen`）、扩展叶双资产契约、多文档专题规划与四端清单流转规程。
  - **斜杠菜单分层与持久化只读复核伙伴（`.agents/agents/`）**：动作与工作流型技能（`kanri-*`、`meta-skill-distiller`、`repo-facade-design`）保留在 `/` 菜单中可见，其余纯背景认知、技术栈心法、交付观念与风格技能通过 `disable-slash-command: true` 隐去菜单入口并继续按需自动激活；多文件改造收尾时，可请 `.agents/agents/` 下的只读复核伙伴 `spi-arch-auditor`（后端三模块依赖、单叶零互导、OpenAPI/存储拓扑与历史保护意图）或 `ui-craft-reviewer`（前端场域气质、交互物理与五语种边界）帮忙做一次独立复核，并在收尾后跑一次 `make -C backend doccheck`。

## 三、分层验证命令（默认在 Linux 环境执行）

### 后端（在 `backend/` 下执行）

| 适用变更面 | Linux 命令 |
|---|---|
| 新检出或切换工作树预热 | `make prepare` |
| 单叶内部逻辑、DTO 或词条秒级快测 | `./tools/go --fast test -count=1 ./extensions/domains/<group>/<leaf>/...` |
| 导入边界、薄入口、测试卫生与命令存活 | `make arch-static`（或 `make test-l1`） |
| 按 SPI 依赖图自动跑受影响闭包 | `make gate-auto`（仅看计划：`./tools/go --fast run ./tools/testgate -tier=auto -plan-only`） |
| 路由、OpenAPI、配置键、存储槽位、`ds:` 字段或 `.md` 文档 | `make surface-check` 与 `make doccheck` |
| 三模块静态检查与全量终验（外置测试副本集按需启停 `make dev-db-up` / `make dev-db-down`） | `make vet`、`make verify`、`make race` |

### 客户端工作区、命令行与开发脚手架

| 工作区 | 适用变更面 | 验证命令 |
|---|---|---|
| **`frontend/`** | OpenAPI 与站点配置契约零漂移检查 | `pnpm --dir frontend run sync:openapi:check`、`pnpm --dir frontend run sync:site-config:check` |
| **`frontend/`** | 架构边界、五语种对齐、类型检查、Web 独立构建与桌面端内嵌构建 | `pnpm --dir frontend run test:arch`、`pnpm --dir frontend run typecheck`、`pnpm --dir frontend run build`、`pnpm --dir frontend run build:desktop` |
| **`console/`** | OpenAPI 契约零漂移与死代码/依赖检查 | `pnpm --dir console run api:check`、`pnpm --dir console run knip` |
| **`console/`** | 静态检查、五语种与浏览器组件测试、生产构建 | `pnpm --dir console run lint`、`pnpm --dir console run test`、`pnpm --dir console run build` |
| **`desktop-win/`** | 嵌入式托盘前端（Linux 可跑，产物写入 `desktop-win/internal/webui/dist`）与原生同步引擎（Windows 执行） | `pnpm --dir frontend run build:desktop`；Windows 原生：`cd desktop-win && CGO_ENABLED=0 go test -count=1 ./...` |
| **`cli/`** | 命令行客户端纯静态构建与单测 | `CGO_ENABLED=0 go test -count=1 ./...` |
| **`dev-scaffold/`** | 容器拓扑校验与全栈热重载联调（默认 Web `:5173`、Console `:5174`、Backend `:30000`） | `docker compose --profile full config --quiet`、`docker compose up --watch` |
