# Kanri 开发脚手架

Kanri 开发脚手架基于 Docker Compose 与 Compose Watch 编排一端一容器的 Linux 本地联调环境，宿主机无需运行 Go、Node.js 或 pnpm 进程。Go 后端（`:30000`）使用 Air 进行增量重编与优雅热重启，Web 用户端（`frontend/apps/web`，`:5173`）与管理控制台（`console/`，`:5174`）均使用 Vite 8 HMR 与 TanStack Router 路由自动生成实时渲染源码改动；开发镜像与 `deploy/` 生产镜像物理隔离。

## 快速开始

环境要求：Docker Engine 24+ 与 Docker Compose v2.33+（Windows / macOS 使用 Docker Desktop 或 OrbStack，Linux 安装 `docker` 与 `docker-compose` 插件）。

```sh
cd dev-scaffold
cp .env.example .env
docker compose up --watch
```

首次启动在空数据卷上运行时：
1. 查看 `backend` 容器启动日志中输出的 `Setup Token`；
2. 打开管理控制台初始化向导 `http://localhost:5174/setup`，输入令牌并完成默认三库 SQLite 拓扑与首个管理员账号创建；
3. 打开 Web 用户工作区 `http://localhost:5173` 开始联调。

各服务均启用 `initial_sync: true`，停机期间切换分支、合并或修改源码后直接启动即自动对齐最新工作区。热重载覆盖范围如下：

| 服务 | 监听范围 | 重载机制 |
|---|---|---|
| `backend` / `realtime-gateway` / `async-worker` | `backend/` 下 Go 源码、配置及内嵌资源（`.go` / `.json` / `.yaml` / `.yml` / `.toml` / `.html` / `.txt` / `.tmpl`） | Air 执行 `./tools/go --fast build -ldflags="-w"` 增量重编，编译出错时保留旧进程在线，成功后发 `SIGINT` 优雅排空切换；改 `air.toml` 自动重启；改 `go.mod` / `go.sum` 自动重建镜像。模块与编译缓存持久化在 `backend_go_modcache` 与 `backend_go_buildcache` 卷中，各容器 `devgo` 与 `go.work` 相互隔离 |
| `web` | `frontend/` 下 `apps/web` 与 `packages/*` 源码、样式、五语种词包与静态资源 | Vite 8（Rolldown/Oxc）HMR 与 TanStack Router 路由自动生成实时更新，暴露 `/_web/healthz` 探针与 `/api/runtime-env`，并通过容器内网代理 `/api/*`（`/api/runtime-env` 除外，含 WebSocket/SSE）、`/collab/*`、`/healthz`、`/readyz` 到 `backend:30000`；改 `apps/web/vite.config.ts` 自动同步并重启；改 `frontend/package.json`、`apps/web/package.json` 或 `pnpm-lock.yaml` 自动重建 |
| `console` | `console/` 下管理页、组件、路由树、多语言与样式 | Vite 8 HMR 与 TanStack Router 路由自动生成实时更新，内网代理 `/api`（含 WebSocket）到 `backend:30000`；改 `vite.config.ts` 自动重启；改依赖锁文件自动重建 |

## 常用命令

| 命令 | 说明 |
|---|---|
| `docker compose up --watch` | 启动核心三容器（`backend` + `web` + `console`）并开启源码实时同步与热重载 |
| `docker compose --profile office up --watch` | 同时启动预热 Gotenberg 8 容器（配合 `.env` 设置 `DOCCONVERTER_EXTERNAL_URL=http://gotenberg:3000` 测试高保真 Office 预览） |
| `docker compose --profile realtime --profile workers up --watch` | 同时启动独立 `realtime-gateway` 与 `async-worker` 容器（共享 Air 热重启） |
| `docker compose --profile postgres --profile mongodb --profile redis up --watch` | 启动 PostgreSQL 17、MongoDB 8.0 副本集与 Redis 7，用于控制台 `/storage` 动态探测与在线跨引擎热切 |
| `docker compose --profile meilisearch up --watch` | 启动 Meilisearch v1.13 容器联调全文检索 |
| `docker compose --profile full up --watch` | 启动全部应用端、异步端、Office 转换器与外置存储/检索容器 |
| `docker compose --profile full config --quiet` | 静态校验 Compose 拓扑与全部 Profile 语法 |
| `docker compose exec backend ./tools/go run ./tools/extcatalog generate -profile serverfull` | 在 Linux 后端容器内重新生成静态选集绑定 |
| `docker compose down` | 停止并移除容器（保留命名卷中的本地数据与 Go 编译缓存） |
| `docker compose down -v` | 停止容器并清空当前实例全部本地开发数据卷与缓存卷 |

## 拓扑配置

端口、协议与跨端接线集中定义于 [`.env.example`](.env.example)（本地修改写入 `.env`，已被 `.gitignore` 忽略）：

| 配置项 | 默认值 | 作用 |
|---|---|---|
| `KANRI_DEV_PROJECT` | `kanri-dev` | Compose 实例标识；多工作树并行联调时修改此值与宿主机端口即可隔离容器、网络与数据卷 |
| `KANRI_BIND_ADDR` | `127.0.0.1` | 宿主机端口绑定地址；局域网调试可改为 `0.0.0.0`，并将局域网来源加入 `ALLOWED_BROWSER_ORIGINS` 与 `KANRI_DEV_ALLOWED_HOSTS` |
| `BACKEND_PORT` / `WEB_PORT` / `CONSOLE_PORT` | `30000` / `5173` / `5174` | 宿主机对外端口（Backend `:30000`、Web `:5173`、Console `:5174`），同步联动 `web`、`console` 的开发服务端口与 Origin 白名单 |
| `AUTH_SESSION_COOKIE_SECURE` | `false` | 明文 HTTP 本地联调默认开启 `kanri_session_http` 隔离会话；切换自签直连 HTTPS 时改为 `true` |
| `ALLOWED_BROWSER_ORIGINS` | 本地 `5173` 与 `5174` 来源 | 同步注入 `CORS_ALLOWED_ORIGINS`、`ADMISSION_ALLOWED_ORIGINS` 与 `REALTIME_ALLOWED_ORIGINS` |
| `DOCCONVERTER_EXTERNAL_URL` | 空（内置纯 Go 转换） | 启用 `--profile office` 时设为 `http://gotenberg:3000` |
| `DATABASE_MODE` / `DATABASE_URI` | 空（`/data` 三库隔离 SQLite） | 可留空由控制台 `/storage` 热切，或直连 `postgres://kanri:kanri@postgres:5432/kanri_dev?sslmode=disable`、`mongodb://mongodb:27017/?replicaSet=kanri-dev` |

## 目录结构

```text
dev-scaffold/
├── compose.yaml                        # 一端一容器拓扑编排、健康检查、Profile 与 Compose Watch 实时同步定义
├── .env.example                        # 端口、内网协议、Origin 白名单与可选外置依赖接线模板
├── air.toml                            # Go 后端跨三模块增量重编（-ldflags="-w"）、出错保活与 SIGINT 排空配置
├── backend.Dockerfile                  # Go 1.27.5 + Air 热重启镜像及配套 .dockerignore
├── web.Dockerfile                      # Node 22 + pnpm 12.26 + Vite 8 Web 用户端开发镜像（上下文 ../frontend）及配套 .dockerignore
└── console.Dockerfile                  # Node 26 + pnpm 12.23 + Vite 8 管理控制台 HMR 镜像及配套 .dockerignore
```

## 文档

| 文档 | 内容 |
|---|---|
| [仓库总览](../README.md) | 系统功能、整体架构与全部子工程索引 |
| [后端说明](../backend/README.md) | Go 微内核、三库多存储拓扑与后端分层验证命令 |
| [Web 用户端与统一前端说明](../frontend/README.md) | Vite 8 + TanStack Router 用户工作区与统一前端 Monorepo 命令、契约与目录结构 |
| [管理控制台说明](../console/README.md) | React 19 管理控制台本地命令与接入说明 |
| [生产 Docker 部署](../deploy/README.md) | 与开发脚手架隔离的独立生产镜像与一键部署脚本 |
