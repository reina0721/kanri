# AGENTS.md — Kanri Engineering Constitution

本文件是检出目录本地生效的仓库级工程边界与验证入口路标（由 `.agents/templates/AGENTS.md` 派生，根目录 `/AGENTS.md` 被 `.gitignore` 忽略）。

**上下文分工原则（零重复）**：本文件仅陈述代码树无法直接推断的**当前仓库客观契约与验证命令**。通用元认知、跨栈第一性原理、技术栈与赛道专项准则、上线质量关卡及本仓工具流，统一由运行时按 `.agents/skills/*/SKILL.md` 顶部的 `description` 按需触发加载，不在此处重复抄写。

## 一、系统硬边界

1. **Linux 唯一本地运行环境**：
   - `backend/`、`web/`、`console/`、`cli/` 与 `dev-scaffold/` 的构建、测试、调试与实时热重载联调一律在 Linux 环境执行（原生 Linux、WSL、`.devcontainer/` 或 `dev-scaffold/` 容器），严禁在 Windows 宿主机直接运行项目进程；仅 `desktop-win/` 涉及 Win32/Wails 原生二进制编译与系统 API 测试时面向 Windows。
2. **后端三模块单向依赖与单叶自治**：
   - `backend/kernel`（纯标准库）← `backend/contracts`（仅标准库 + `kernel`）← `backend`（组合 `system`、`platform`、`domains`、`integrations`、`assemble` 与 `catalog/*`），零反向依赖。
   - 扩展叶之间禁止直接 `import` 彼此包（含测试）；跨叶协作由消费叶就地声明最小窄接口，经 `extcatalog generate` 静态绑定；不使用包级 `init()` 自注册、可变全局单例或 `context.WithValue` 隐式传业务依赖；`extension.go` 薄入口注册期零 I/O、零读配置、零起协程；停机严格遵循**先停新请求准入 → 等待在途任务有界排空 → 逆序释放底层资源**。
3. **零配置多存储拓扑与单叶本地事务**：
   - 业务与平台层零数据库/中间件驱动依赖，持久化结构体统一使用 `ds:"..."` 标签；空配置默认通过 `<dataDir>/topology.json`（Schema v2）拉起 3 份纯 Go WAL SQLite（`config.db`、`data.db`、`audit.db`，`jobs` 默认复用 `data.db`），支持在线热切至 PostgreSQL / MongoDB / Redis / S3 / NATS。
   - 跨扩展叶不共享底层数据库事务，统一采用单叶本地事务配合事务发件箱或幂等补偿。
4. **多工作区契约耦合与独立演进**：
   - `backend/extensions/catalog/serverfull/openapi.generated.json` 是 `web/`（React 19 + Vite，另含 `site-config:generate`）与 `console/`（React 19 + Vite）的唯一 OpenAPI 类型真源，严禁手抄后端 DTO；`desktop-win/`（Go + Wails v3 + React 19 + SQLite WAL）与 `cli/`（Go Cobra）消费同一套 REST / WS / SSE 契约；`dev-scaffold/` 专职 Linux 容器化实时热重载联调，与 `deploy/` 生产镜像物理隔离。
   - 功能清单按 `backend` / `web` / `console` / `desktop-win` 四端物理分卷于 `backend/docs/plans/*-features-*.md`，单次仅推进被勾选端。

## 二、全局争用点与 `.agents/skills/` 分层体系

- **并发争用热点**：`backend/{kernel,contracts,go.mod}`、`backend/extensions/{assemble,catalog}`、`backend/docs/specs/surface-lock.json`、`backend/tests/compat/*`、`backend/.cache/`（各 Worktree 独立持有 `.cache/go.work`）。多会话并发修改时加载 `kanri-workspace-coordination`；生成文件冲突一律丢弃冲突标记后重跑对应生成器。
- **`.agents/skills/` 正交分层结构**（前四类与蒸馏器均保持 100% 跨仓库可移植、零本仓路径硬编码）：
  - **跨物种通用公理与蒸馏器**：顶层推演与边界判断 `autonomous-thinking-and-breakthrough`、认知蒸馏与双盲验真 `meta-skill-distiller`、跨栈底座 `architect-design-mindset`、`frontend-design-mindset`（仅跨画风界面物理与人体工学底线）、`api-contract-and-usage-design`、`context-ripple-and-sync`、`direct-technical-writing`、`repo-facade-design`；
  - **技术栈与系统层专项**：严格按已选语言、框架或系统层触发——`master-go-pike-cox`、`master-systems-hashimoto-fitzpatrick`、`master-data-kleppmann-ousterhout`、`master-monolith-dhh-linsley`、`master-web-roe-harris`、`master-vue-evan-you`、`master-react-abramov-vercel`、`master-craft-rauno-emil`；
  - **通用生产交付关卡**：`lifecycle-wedge-and-scope`、`lifecycle-adversarial-qa`、`lifecycle-capacity-and-cost`、`lifecycle-security-and-antiabuse`、`lifecycle-ship-and-deploy`、`lifecycle-sre-and-antifragile`、`lifecycle-public-launch-readiness`；
  - **选配场域、垂直赛道与特定风格包**：仅在对应产品场域、垂直业务或显式选定风格时激活——效率工作台 `master-design-karri-jobs`、消费级视觉世界 `master-design-world-and-delight`、流媒体与实时房间 `master-media-realtime-streaming`、社区生态 `master-product-community-soul`、早期网络冷启动 `master-growth-pg-coldstart`（以及按需独立挂载的 `style-luminous-acrylic-expressive` 等 `style-*` 特定视觉流派包）；
  - **本仓工作流适配层（`kanri-*`）**：承载 Kanri 专属工具链（`extcatalog`、`taskcoord`、`surfacecheck`、`testgate`、`doccheck`）与四端清单流转规程——`kanri-workspace-coordination`、`kanri-backend-architecture`、`kanri-contracts-and-delivery`、`kanri-gates-and-tooling`、`kanri-review-and-reliability`、`kanri-perf-and-postmortem`、`kanri-prose-and-cot-hygiene`。

## 三、分层验证命令（默认在 Linux 环境执行）

### 后端（在 `backend/` 下执行）

| 适用变更面 | 命令 |
|---|---|
| 新检出或切换工作树预热 | `make prepare` |
| 单叶秒级回归 | `./tools/go --fast test -count=1 ./extensions/domains/<group>/<leaf>/...` |
| 导入边界、薄入口、命令存活与测试卫生 | `make arch-static`（或 `make test-l1`） |
| 按 SPI 依赖图自动跑受影响闭包 | `make gate-auto`（仅预览：`./tools/go --fast run ./tools/testgate -tier=auto -plan-only`） |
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
