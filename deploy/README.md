# Kanri Docker 部署

[后端](#后端) · [Console](#console) · [Web](#web) · [参数](#参数) · [跨服务器与直接-HTTPS](#跨服务器与直接-https) · [升级与回退](#升级与回退)

每个服务只执行对应的一条命令。首次安装和升级使用相同入口。命令在 Linux 主机的 Bash 中执行，需要可访问本机 Docker Engine 的账户、BuildKit、curl、sha256sum 和常用 Unix 工具。查询发布渠道时使用 jq，主机没有 jq 时脚本通过 Docker 运行 jq。目标平台支持 Linux AMD64 和 ARM64。

三端脚本均来自 `main` 主分支，部署版本由 `--version` 从 [GitHub Releases](https://github.com/reina0721/kanri/releases) 选择。当前发布的 [v0.1.0-rc.25](https://github.com/reina0721/kanri/releases/tag/v0.1.0-rc.25) 属于预览版。需要固定脚本本身时，把命令 URL 中的 `/main/` 替换为对应的 `/v0.1.0-rc.25/`，并传入同一版本标签。

## 发布渠道

| 部署参数 | Git 标签格式 | GitHub Release |
| --- | --- | --- |
| `--version preview`（默认） | `vX.Y.Z-后缀`，如 `v0.1.0-rc.25` | 最新公开预览版，标记为 Pre-release |
| `--version stable` | `vX.Y.Z`，如 `v0.1.0` | 最新公开正式版，发布时标记为 Latest |
| `--version v0.1.0-rc.25` | 完整标签 | 固定下载该版本，不跟随渠道更新 |

渠道按发布时间排序，同时核对版本标签和 GitHub 的预览标记，忽略草稿。所选渠道没有公开版本时，脚本在替换容器前停止。正式版和预览版互不回退。

## 同机部署

以下命令将宿主机端口绑定到本机，浏览器从本机的 `localhost` 访问。三端共享一个按需创建的 Docker 网络。连接其他服务器时，替换命令末尾的地址和端口，或使用[直接 HTTPS 示例](#跨服务器与直接-https)。

### 后端

```bash
set -o pipefail && curl -qfsSL https://raw.githubusercontent.com/reina0721/kanri/main/deploy/backend/deploy.sh | bash -s -- \
  --repo reina0721/kanri --version preview --platform auto \
  --release-base '' --image kanri-backend --image-tag auto \
  --container-name kanri-backend --network kanri --restart unless-stopped \
  --host-ip 127.0.0.1 --host-port 30000 --listen-host 0.0.0.0 --listen-port 30000 \
  --health-timeout 330 --tls-mode proxy \
  --tls-cert '' --tls-key '' \
  --data-dir /opt/kanri/data --container-data-dir /data \
  --server-env prod --root-domain '' --setup-require-token true --session-cookie-secure true \
  --web-url http://localhost:5173 --console-url http://localhost:5174 \
  --allowed-origins http://localhost:5173,http://localhost:5174 --trusted-proxies '' \
  --log-level info --max-file-bytes 536870912 \
  --general-worker true --heavy-worker true
```

持久化目录包含 `topology.json`、本地数据库、本地对象和签名材料。首次建站打开 [Console 初始化向导](http://localhost:5174/setup)，使用后端容器启动日志中的 Setup Token 创建管理员。自定义 Console 地址时访问对应的 `/setup`。代理访问需要令牌，请限制日志访问权限。

### Console

```bash
set -o pipefail && curl -qfsSL https://raw.githubusercontent.com/reina0721/kanri/main/deploy/console/deploy.sh | bash -s -- \
  --repo reina0721/kanri --version preview --platform auto \
  --release-base '' --image kanri-console --image-tag auto \
  --container-name kanri-console --network kanri --restart unless-stopped \
  --host-ip 127.0.0.1 --host-port 5174 --listen-host 0.0.0.0 --listen-port 8080 \
  --health-timeout 60 --tls-mode proxy \
  --tls-cert '' --tls-key '' \
  --api-target http://kanri-backend:30000 \
  --public-url http://localhost:5174 --web-url http://localhost:5173
```

管理入口为 [http://localhost:5174](http://localhost:5174)。`--api-target` 供容器访问，`--web-url` 供浏览器跳转。

### Web

```bash
set -o pipefail && curl -qfsSL https://raw.githubusercontent.com/reina0721/kanri/main/deploy/web/deploy.sh | bash -s -- \
  --repo reina0721/kanri --version preview --platform auto \
  --release-base '' --image kanri-web --image-tag auto \
  --container-name kanri-web --network kanri --restart unless-stopped \
  --host-ip 127.0.0.1 --host-port 5173 --listen-host 0.0.0.0 --listen-port 8080 \
  --health-timeout 60 --tls-mode proxy \
  --tls-cert '' --tls-key '' \
  --api-target http://kanri-backend:30000 \
  --public-url http://localhost:5173 --console-url http://localhost:5174
```

用户入口为 [http://localhost:5173](http://localhost:5173)。`--console-url` 填管理台根地址，初始化链接会追加 `/setup`。

## 参数

支持 `--参数 值` 和 `--参数=值`。省略参数使用下表默认值。`''` 表示空值。`--help` 展示脚本选项。脚本不会从当前目录、宿主机的项目环境变量或旧容器读取部署配置。每次重跑需带上要保留的自定义参数。站点已保存的业务数据和存储拓扑保留在后端数据目录中。

### 通用参数

| 参数 | 类型与默认值 | 用途 |
| --- | --- | --- |
| `--repo` | 字符串 `reina0721/kanri` | GitHub 公共仓库，格式为 `owner/repo` |
| `--version` | 字符串 `preview` | `preview` 选预览版，`stable` 选正式版，也可指定完整标签。查询失败、渠道为空或附件缺失时停止 |
| `--release-base` | URL，空 | 由仓库生成 `https://github.com/<repo>/releases/download`。显式镜像地址需提供相同的 `/<tag>/<文件>` 路径。仅受信任的本机测试可用 HTTP。该地址能提供参与构建的 Dockerfile |
| `--platform` | 枚举 `auto` | 采用 Docker 服务端平台，可指定 `linux/amd64` 或 `linux/arm64`。异构运行需要主机支持模拟 |
| `--image` | 镜像名 | 后端、Console、Web 分别为 `kanri-backend`、`kanri-console`、`kanri-web`，不含标签 |
| `--image-tag` | 字符串 `auto` | 自动使用解析出的版本标签。可改为固定标签，如 `staging` |
| `--container-name` | 容器名 | 三端默认值分别为 `kanri-backend`、`kanri-console`、`kanri-web`，与镜像名独立。改名会创建新实例 |
| `--network` | 网络名 `kanri` | 指定自定义 Docker 网络，缺失时创建。同机互访使用相同网络 |
| `--host-ip` | IPv4 `127.0.0.1` | 宿主机发布地址。`0.0.0.0` 对所有 IPv4 网卡开放，需配置相应的访问限制 |
| `--host-port` | 整数 1–65535 | 后端 `30000`、Console `5174`、Web `5173`，用于宿主机端口映射 |
| `--listen-host` | IPv4 `0.0.0.0` | 容器内部监听地址，须能从容器网卡访问 |
| `--listen-port` | 整数 1–65535 | 后端 `30000`、Console 和 Web `8080`。同网容器直连使用此端口 |
| `--restart` | 枚举 `unless-stopped` | 也支持 `no`、`always`、`on-failure` 及 `on-failure:N` |
| `--health-timeout` | 正整数秒 | 后端 `330`，前端各 `60`。等待新容器可用的时限 |
| `--tls-mode` | 枚举 `proxy` | 容器提供 HTTP，适用于 localhost 或上游 HTTPS 代理。`direct` 由本容器终止 TLS |
| `--tls-cert`、`--tls-key` | 文件绝对路径，均为空 | `direct` 必填，分别为 PEM 证书链和私钥，按只读方式挂载 |

### 后端参数

| 参数 | 类型与默认值 | 用途 |
| --- | --- | --- |
| `--data-dir` | 绝对路径 `/opt/kanri/data` | 专用的宿主机持久化目录，缺失时由 Docker 创建。空目录授权 UID 65532，已有数据须允许该用户读写 |
| `--container-data-dir` | 绝对路径 `/data` | 容器内挂载点及 `KANRI_DATA_DIR`。拓扑中的路径依赖此挂载点 |
| `--server-env` | 枚举 `prod` | `SERVER_ENV`，支持 `prod`、`stg`、`dev` |
| `--root-domain` | 域名，空 | `SERVER_ROOT_URL`，默认 Cookie 限当前主机。共享 Cookie 时用受信任的裸父域名，如 `example.com`，不含协议、路径或端口 |
| `--web-url` | URL `http://localhost:5173` | `KANRI_WEB_URL`，邮件登录链接的默认入口。已保存的 `site.branding.publicBaseUrl` 优先 |
| `--console-url` | URL `http://localhost:5174` | `KANRI_CONSOLE_URL` 的根地址，脚本追加 `/setup` |
| `--allowed-origins` | 逗号分隔，`auto` | 自动采用 Web、Console 的公开地址。显式设置同时传给 `CORS_ALLOWED_ORIGINS` 和 `ADMISSION_ALLOWED_ORIGINS` |
| `--trusted-proxies` | 逗号分隔的 CIDR 或 `auto`，空 | `ADMISSION_TRUSTED_PROXIES`，设为 `auto` 时自动读取目标 Docker 网络 IPAM 子网，也可显式填写受信任转发节点 |
| `--setup-require-token` | 布尔 `true` | 回环访问也要求设置令牌。设为 `false` 仍会校验远程请求 |
| `--session-cookie-secure` | 布尔 `true` | `AUTH_SESSION_COOKIE_SECURE`。默认为 `true`，浏览器会话与分享访客 Cookie 强制带 `Secure`。仅在纯内网或临时无证书明文 HTTP 场景且 `--tls-mode proxy` 下可显式设为 `false`（分别以 `kanri_session_http`、`kanri_console_session_http` 与 `kanri_share_visitor_local` 与 HTTPS 隔离）；非回环 `http://` 地址未设为 `false` 时脚本会在替换容器前停止 |
| `--log-level` | 枚举 `info` | `debug`、`info`、`warn`、`error` |
| `--max-file-bytes` | 正整数 `536870912` | `STORAGE_MAX_FILE_BYTES`，默认 512 MiB，站点或空间配额还可降低上限 |
| `--general-worker`、`--heavy-worker` | 布尔，均为 `true` | 分别启用普通任务和重型任务 |
| `--set` | 可重复，默认无 | `KEY=VALUE`，支持后端声明的其他项目配置，例如 `--set KANRI_STARTUP_BUDGET=5m --set AUTH_SESSION_VALIDATION_MODE=coherent` |
| `--set-file` | 可重复，默认无 | `KEY=/绝对路径`，只读挂载后在容器内读取，例如 `--set-file STORAGE_SIGNING_SECRET=/etc/kanri/signing.secret` |

额外配置键可查阅[后端配置示例](../backend/.env.example)和[配置声明](../backend/docs/specs/surface-lock.json)的 `configUnits`。专用参数对应的键不能重复传入。`--set` 的值可能出现在命令历史和 Docker 元数据中。凭据使用 `--set-file`，轮换时保留旧容器所需的旧文件。默认由初始化向导配置数据库、缓存和对象存储。预先指定 `DATABASE_MODE` 或 `DATABASE_URI` 会改变首次启动流程。旧版数据库连接还可传 `DATABASE_NAME`、`DATABASE_EMBEDDED_PATH`、`DATABASE_USERNAME`、`DATABASE_PASSWORD` 和 `DATABASE_TLS_{CA,CERT,KEY}_BASE64`。`KANRI_STORE_*` 仅记录覆盖标记，存储连接仍由向导或 Console 配置。

### Console 和 Web 参数

| 参数 | 类型与默认值 | 用途 |
| --- | --- | --- |
| `--api-target` | URL `http://kanri-backend:30000` | Nginx 访问后端的地址。后端改名或更改监听端口后同步修改此值 |
| `--public-url` | URL | Console `http://localhost:5174`、Web `http://localhost:5173`。用于生成代理协议、服务域名和页面公开地址 |
| `--web-url` | URL `http://localhost:5173` | 仅 Console 使用，控制打开 Web 的链接 |
| `--console-url` | URL `http://localhost:5174` | 仅 Web 使用，控制管理入口及初始化向导链接 |

各 URL 采用 `http[s]://主机[:端口]` 格式，三个服务各自使用根路径。浏览器通过当前站点访问 `/api`、`/healthz` 和 `/readyz`。Nginx 转发 WebSocket、SSE、上传和下载，校验 HTTPS 后端证书。前端互访地址在容器启动时写入首页，重新部署即可更改。公开分享链接优先使用站点已保存的公开地址。

## 跨服务器与直接 HTTPS

每台主机运行自己的命令。将示例域名、监听地址和现有证书绝对路径换成部署环境的值。三个示例各占用所在主机的 443 端口。API 域名须能从前端容器解析，证书链须受信任。对外登录使用 HTTPS，浏览器会校验会话 Cookie 的 Secure 属性。

### 后端 HTTPS

```bash
set -o pipefail && curl -qfsSL https://raw.githubusercontent.com/reina0721/kanri/main/deploy/backend/deploy.sh | bash -s -- \
  --repo reina0721/kanri --version preview --platform auto \
  --release-base '' --image kanri-backend --image-tag auto \
  --container-name kanri-backend --network kanri --restart unless-stopped \
  --host-ip 0.0.0.0 --host-port 443 --listen-host 0.0.0.0 --listen-port 30000 \
  --health-timeout 330 --tls-mode direct \
  --tls-cert /etc/kanri/backend/fullchain.pem --tls-key /etc/kanri/backend/privkey.pem \
  --data-dir /opt/kanri/data --container-data-dir /data \
  --server-env prod --root-domain example.com --setup-require-token true --session-cookie-secure true \
  --web-url https://files.example.com --console-url https://manage.example.com \
  --allowed-origins https://files.example.com,https://manage.example.com --trusted-proxies '' \
  --log-level info --max-file-bytes 536870912 \
  --general-worker true --heavy-worker true
```

### Console HTTPS

```bash
set -o pipefail && curl -qfsSL https://raw.githubusercontent.com/reina0721/kanri/main/deploy/console/deploy.sh | bash -s -- \
  --repo reina0721/kanri --version preview --platform auto \
  --release-base '' --image kanri-console --image-tag auto \
  --container-name kanri-console --network kanri --restart unless-stopped \
  --host-ip 0.0.0.0 --host-port 443 --listen-host 0.0.0.0 --listen-port 8080 \
  --health-timeout 60 --tls-mode direct \
  --tls-cert /etc/kanri/console/fullchain.pem --tls-key /etc/kanri/console/privkey.pem \
  --api-target https://api.example.com \
  --public-url https://manage.example.com --web-url https://files.example.com
```

### Web HTTPS

```bash
set -o pipefail && curl -qfsSL https://raw.githubusercontent.com/reina0721/kanri/main/deploy/web/deploy.sh | bash -s -- \
  --repo reina0721/kanri --version preview --platform auto \
  --release-base '' --image kanri-web --image-tag auto \
  --container-name kanri-web --network kanri --restart unless-stopped \
  --host-ip 0.0.0.0 --host-port 443 --listen-host 0.0.0.0 --listen-port 8080 \
  --health-timeout 60 --tls-mode direct \
  --tls-cert /etc/kanri/web/fullchain.pem --tls-key /etc/kanri/web/privkey.pem \
  --api-target https://api.example.com \
  --public-url https://files.example.com --console-url https://manage.example.com
```

已有 HTTPS 网关时，各服务仍可单独选择 `--tls-mode proxy`，去掉证书参数，宿主机端口只能由受信任的网关访问。`--public-url`、`--web-url` 和 `--console-url` 继续填写浏览器使用的 HTTPS 地址。`--api-target` 使用对应后端的实际内部协议和端口。

纯内网或等待域名证书生效前的临时明文 HTTP 试跑场景下，需将三端 `--host-ip` 改为 `0.0.0.0`（或实际内网网卡）、填入对应的 `http://<IP>:<端口>` 地址，并在后端显式传入 `--session-cookie-secure false`。切换到 HTTPS 后应改回 `--session-cookie-secure true`。

## 升级与回退

重跑对应服务的完整命令。`preview` 和 `stable` 在每条命令执行时各自解析一次。需要严格一致的版本时，三条命令都指定同一完整标签。切回旧版同样只需修改 `--version` 并重跑。保留相同容器名、仓库、数据目录和应用参数。

每次执行都会获取所选版本的 `SHA256SUMS` 和 Dockerfile，校验 Dockerfile 后禁用构建缓存，重新下载并核验归档。后端取 `bundle-linux-<架构>.tar.gz` 中的服务程序，两个前端分别取 `kanri-console.tar.gz` 和 `kanri-web.tar.gz`。校验值来自同一发布源，请仅使用可信仓库和镜像地址。

- 下载、校验或构建失败时，原容器保持运行。同名容器缺少本服务的归属标记时，脚本拒绝接管。
- 替换期间会短暂停机。启动或健康检查失败时，脚本移除本次候选容器并恢复原容器。成功后删除旧容器，保留数据目录和旧镜像。
- 后端检查 `/healthz` 和 `/readyz`。首次建站前 `/readyz` 返回 503 时，还会确认系统处于初始化状态。前端检查本地首页，允许后端尚未部署。打开前端的 `/healthz` 可检查代理链路。
- 容器回退不能撤销数据库变更。涉及数据库迁移时先备份全部数据和外部数据库，确认目标版本兼容后再切换。

## 维护

后端五服务容器与脚本（`backend`、`realtime-gateway`、`async-worker`、`data-maintenance`、`system-updater`）以及非 root Nginx（带 Docker `HEALTHCHECK`）`console`、`web` 镜像模板由 [deploygen](../backend/tools/deploygen/main.go) 生成。修改模板或项目配置声明后，在 `backend/` 运行 `./tools/go --fast run ./tools/deploygen`。生成结果由 [一致性测试](../backend/tools/deploygen/main_test.go) 校验。

## 云原生编排与反向代理模板

- **Docker Compose 生产编排（`deploy/compose/`）**：提供 `docker-compose.yml` 与 `.env.example`，默认仅启动轻量三端（`backend`、`web`、`console`）与持久化卷，面向 1C1G 小内存主机默认不强绑 Gotenberg/LibreOffice，Office 只读预览优先在用户浏览器侧渲染（建议在 1C1G Linux 宿主机挂载 1–2 GB Swap 防止突发内存波动）。按需通过 Docker Compose Profiles 启用可选组件：`--profile office-render`（Gotenberg 服务端转换/强安全光栅化）、`--profile office-edit`（OnlyOffice Document Server 外置在线编辑，节点离线时自动无感降级为纯前端只读预览），以及 `postgres`、`redis`、`meilisearch`、`clamav`、`ollama`、`qdrant`。
- **Kubernetes Helm Chart（`deploy/helm/kanri/`）**：支持零停机滚动升级策略、默认预热 Gotenberg 服务、配置持久化 PVC、服务发现、Ingress 路由与资源限额声明。
- **反向代理模板（`deploy/proxy/`）**：提供 `nginx.conf`、`Caddyfile` 与 `traefik.yml`，完整配置 WebSocket/SSE 透传、大文件上传超时、安全响应头与转发标头。
- **多架构 OCI 镜像与签名发布**：[发布流程](../.github/workflows/release.yml) 在标签发布时执行 `localrelease -audit`（漏洞报告、CycloneDX SBOM、许可证清单）与 `-publish-feed`（Ed25519 签名 `Update Feed v1`），并向 GHCR 推送 `linux/amd64` 与 `linux/arm64` 多架构镜像。

## Continuous WAL / PITR (SQLite Litestream v0.5 & PostgreSQL WAL-G / pgBackRest)

Kanri 内置的 `system.backup` 提供应用层多目标 3-2-1 加密（`KBAK1` AES-256-GCM）快照与定期校验演练。需要秒级 RPO / 时间点恢复（PITR）时，在数据库层配合连续 WAL 归档工具使用：

- **SQLite（Litestream v0.5）**：复制 [litestream.yml.example](compose/litestream.yml.example) 为 `deploy/compose/litestream.yml`，填写对象存储桶与区域并设置 `LITESTREAM_ACCESS_KEY_ID` / `LITESTREAM_SECRET_ACCESS_KEY`，通过 `docker compose --profile litestream up -d` 启动边车复制。恢复时先停止后端，执行 `litestream restore -config /etc/litestream.yml -timestamp <RFC3339> /data/kanri.sqlite` 后重新启动。
- **PostgreSQL（WAL-G 或 pgBackRest）**：在 PostgreSQL 主库开启 `wal_level = replica`、`archive_mode = on`，并将 `archive_command` 指向 `wal-g wal-push %p` 或 `pgbackrest --stanza=kanri archive-push %p`。定期执行全量基础备份，并在演练环境中用 `recovery_target_time` 验证 PITR 恢复流程。

[发布流程](../.github/workflows/release.yml) 在 `main` 推送时构建并测试候选产物。发布时向远端推送指向 `main` 历史中某次提交的版本标签。标签决定版本号、后端构建渠道和 GitHub Release 类型。版本号由三段无前导零的非负整数组成，预览后缀用点分隔，支持字母、数字和连字符。标签最长 128 个字符，不含 `+` 构建元数据。

每个标签都触发独立构建。三端安装、升级和回退测试通过后，流程将同一次构建的附件上传到草稿，核对 SHA-256 后公开发布，再从公开下载地址执行部署验证。
