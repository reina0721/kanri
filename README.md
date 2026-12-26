# Kanri — 团队知识与文档协作仓库

Kanri 是面向团队与组织的知识创作与文件管理仓库。在直观的文件夹与文档目录之下，提供空间级单调修订日志、不可变单文件历史快照、SHA-256 内容寻址去重、软删除回收站恢复、三平面细粒度权限控制、1C1G 友好的纯前端高保真 Office 预览（配合可插拔外置在线编辑）、桌面文件夹双向同步及异构多存储拓扑热切换。

## 容器部署

[Kanri v0.1.0-rc.25](https://github.com/reina0721/kanri/releases/tag/v0.1.0-rc.25) 提供面向 Linux AMD64 与 ARM64 的预构建产物。三个核心服务各由一条命令完成首次安装与后续升级，脚本自动拉取 GitHub Release 产物并校验 SHA-256 摘要：

[后端部署](deploy/README.md#后端) · [管理控制台部署](deploy/README.md#console) · [Web 工作区部署](deploy/README.md#web) · [参数与默认值](deploy/README.md#参数) · [跨主机与直连 HTTPS](deploy/README.md#跨服务器与直接-https)

重跑同一命令即可更新至最新预览版；传入 `--version stable` 切换正式版，或传入 `--version v0.1.0-rc.25` 锁定指定版本。升级期间保留后端持久化数据目录，首次启动通过管理控制台 `/setup` 向导完成初始化与首任管理员创建。

[发布流水线](.github/workflows/release.yml) 持续构建并测试 `main` 分支，按提交历史上的版本标签选择[发布渠道](deploy/README.md#发布渠道)（`v1.2.3` 发布正式版，`v1.2.3-rc.1` 发布预览版）。

## 架构

```mermaid
flowchart LR
    Web["web/\n知识工作区 + PWA"] --> Server["cmd/server\nREST API 与流式安全闸口"]
    Console["console/\n管理控制台 (/identity, /dlp, /ai, /storage)"] --> Server
    Desktop["desktop-win/\nWails v3 桌面同步端 + kanri-syncd"] --> Server
    CLI["cli/\nkanri-cli 自动化客户端"] --> Server
    Server --> Reg["system/storage\n异构多存储拓扑注册表与路由"]
    Reg --> ConfigDB["config 角色\nconfig.db (SQLite / PG / Mongo)"]
    Reg --> DataDB["data 与 jobs 角色\ndata.db (SQLite / PG / Mongo)"]
    Reg --> AuditDB["audit 角色\naudit.db (SQLite / PG / Mongo)"]
    Reg --> Blobs["blob 角色\n本地 os.Root / S3 / SeaweedFS / R2"]
    Reg --> CacheBus["cache 与 pubsub 角色\n内存 / Redis / NATS"]
```

## 功能

| 能力域 | 核心设计 |
| --- | --- |
| **异构多存储拓扑与热切换** | 零配置启动通过 `<dataDir>/topology.json`（Schema v2）建立物理隔离的纯 Go WAL SQLite 数据库（`config.db`、`data.db`、`audit.db`）、本地对象存储与内存缓存/总线；支持在控制台 `/storage` 将任意全局角色或单一业务域在线探测、迁移并无重启热切至 PostgreSQL、MongoDB、Redis、S3/SeaweedFS 或 NATS。 |
| **空间原子修订与内容寻址去重** | 每个知识空间维护单调递增的修订序列与不可变文件历史版本，底层由数据库事务与 SHA-256 内容寻址存储（CAS）协同保障去重上传与非破坏性回滚。 |
| **可视化编辑与 1C1G Office 双轨体验** | 支持 Markdown 可视化与源码双模编辑、CSV/TSV 及结构化配置文件编辑；默认由浏览器本地 WASM 管线完成 Word、Excel、PowerPoint 高保真只读预览以减轻低配主机内存负担，并可按需接入外置 OnlyOffice 节点在线编辑（节点离线自动无感退回本地只读预览）。 |
| **三平面细粒度权限引擎** | 融合组织权限边界（Teams SCP）、角色模板（RBAC）与空间/目录/单文件 12 项原子能力 ACL，支持 7 套可定制预设、显式拒绝优先、阻断父级继承（`inheritParent: false`）、隐式路径穿越（`traverseOnly: true`）与 Explain 决策链诊断。 |
| **预览与下载密码学双闸口** | 在线预览流（`GET /api/v1/storage/preview/{token}`，强制 `no-store` 与 `inline`）与原始文件下载流（`GET /api/v1/storage/download/{token}`）采用相互隔离的短周期 HMAC 票据，配合防下载水印蒙版与高密级服务端光栅化。 |
| **桌面双向同步与企业合规治理** | Windows 客户端支持增量扫描、SHA-256 预去重、三阶段原子批次提交与一键回滚、CFAPI 云端按需水合；内置 OIDC / SAML 2.0 / LDAP / SCIM 2.0 联邦、WebAuthn 通行密钥、内容 DLP 与 ClamAV/ICAP 隔离区、法定保留、审计哈希链验真及可选 ACL 隔离语义检索。 |

## 快速开始

无需在宿主机安装 Go、Node.js 或 pnpm，直接使用 Linux 容器开发脚手架拉起全栈热重载环境（Web 工作区 `http://localhost:5173`，管理控制台 `http://localhost:5174`，后端服务 `http://localhost:30000`）：

```sh
cd dev-scaffold
cp .env.example .env
docker compose up --watch
```

启动后从 `backend` 容器日志复制 `Setup Token`，访问 `http://localhost:5174/setup` 完成初始化。

若直接在 Linux、WSL 或 `.devcontainer/` 内编译验证后端：

```sh
cd backend
make prepare
make test-l1
make surface-check
make doccheck
make run
```

运行跨存储引擎兼容与全量终验时，需启动测试用 MongoDB 8.0 副本集、本地 `mongod` 与可写 PostgreSQL 测试库（设置 `KANRI_TEST_POSTGRES_DSN`）：

```sh
cd backend
make dev-db-up
export KANRI_TEST_MONGODB_URI='mongodb://127.0.0.1:27017/?replicaSet=kanri-test'
export KANRI_TEST_MONGO_URI="$KANRI_TEST_MONGODB_URI"
make verify
make release-host
make dev-db-down
```

## 仓库结构

| 目录 | 职责说明 |
| --- | --- |
| [`backend/`](backend/README.md) | 纯 Go（`CGO_ENABLED=0`）四象限微内核后端，包含 6 套静态发行选集、5 个独立可执行入口、静态架构守卫与跨存储兼容测试。 |
| [`web/`](frontend/README.md) | 面向团队成员的 React 19 知识工作区客户端，涵盖空间目录树、多格式只读预览器、可视化与源码编辑器、分片秒传、历史差异对比、评论签出锁与五语种界面。 |
| [`console/`](console/README.md) | 面向管理员的治理控制台，涵盖建站向导、员工生命周期与五步离职交接、身份联邦、部门树、三平面权限中心、异构多存储拓扑编排（`/storage`）、DLP 隔离区与审计验真。 |
| [`desktop-win/`](desktop-win/README.md) | 基于 Wails v3 与纯 Go 构建的 Windows 桌面同步客户端及 `kanri-syncd` 后台服务，支持多账号并发、CFAPI 按需水合、Windows Hello 解锁与纯 Go 安装包制作。 |
| [`cli/`](cli/README.md) | 跨平台命令行工具 `kanri-cli`，支持个人访问令牌与 OAuth 2.0 服务账号认证、CI 文档原子发布、外部知识库导入与运维巡检。 |
| [`dev-scaffold/`](dev-scaffold/README.md) | 基于 Docker Compose Watch 的一端一容器热重载本地联调环境（Go + Air 增量重编，Vite 8 HMR）。 |
| [`deploy/`](deploy/README.md) | 独立生产安装升级脚本、五服务 Dockerfile、Docker Compose 生产编排、Kubernetes Helm Chart 与反向代理配置模板。 |

## 文档

- [全仓工程文档总索引](backend/docs/README.md)
- [后端微内核架构总览](backend/docs/architecture/overview.md)
- [异构多存储拓扑与持久层规范](backend/docs/specs/storage-topology-and-datastore.md)
- [HTTP 响应信封、鉴权与流式安全规范](backend/docs/specs/http-and-auth.md)
- [Web 知识工作区架构与交互细节](frontend/docs/README.md)
- [管理控制台架构说明](console/docs/README.md)
- [飞书 × Notion 云原生办公空间与光学器物实施总契约](project_plan/2026-12-25-feishu-notion-office-paradigm/README.md)
