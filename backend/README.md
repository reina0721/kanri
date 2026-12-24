# Kanri 后端服务（`backend/`）

基于静态编译装配微内核（`kernel/` + `contracts/` + `extensions/` + `tools/extcatalog`）与异构多存储注册表构建的纯 Go（`CGO_ENABLED=0`，Go 1.27.5）后端，支持纯 Go SQLite、PostgreSQL、MongoDB、内存/Redis 缓存、本地/S3 对象存储以及内存/Redis/NATS 发布订阅。

## 容器部署

使用单条命令即可[安装或升级后端容器](../deploy/README.md#后端)，升级期间保留持久化数据挂载目录，初始化向导地址由 `--console-url` 指定。[部署参数与默认值](../deploy/README.md#参数) · [生产 Dockerfile](../deploy/backend/Dockerfile) · [部署脚本](../deploy/backend/deploy.sh)

## 可交付进程（`cmd/`）

各进程入口详情见 [`cmd/README.md`](cmd/README.md)：

| 二进制入口 | 静态选集 | 运行职责 |
| --- | --- | --- |
| `cmd/server` | `serverfull` | 主在线 HTTP/HTTPS API 服务、鉴权管线与预览/下载安全流闸口 |
| `cmd/realtime-gateway` | `realtimegateway` | 无状态 SSE / WebSocket 实时边缘网关（推送 `space.updated`、`space.acl_changed` 等事件） |
| `cmd/async-worker` | `asyncworker` | 后台异步作业进程（领域事件发件箱投递、两阶段孤儿 CAS 对象回收、过期回收站永久清理、导入与检索作业） |
| `cmd/data-maintenance` | `datamaintain` | 索引健康检查、数据保留期清扫与离线修复命令行工具 |
| `cmd/system-updater` | `systemupdater` | 宿主机独立发布代际守护进程，支持签名核验与就绪探针失败自动回滚 |

## 存储拓扑与扩展架构

零配置启动默认在 `<dataDir>/topology.json`（Schema v2）中建立三份物理隔离的纯 Go WAL SQLite 数据库（控制面 `config.db`、业务数据 `data.db`、审计账本 `audit.db`），以及本地内容寻址对象池、内存缓存与内存事件总线。全局角色（`config`、`data`、`audit`、`jobs`、`cache`、`blob`、`pubsub`）与单域覆盖绑定（`bindings[ownerId]`）由 `system/storage` 及 `/api/v1/admin/storage/*` 统一编排。详见[异构多存储拓扑与持久层规范](docs/specs/storage-topology-and-datastore.md)与[扩展分层架构](extensions/README.md)。

## 领域扩展模块（`extensions/domains/`）

- **`identity/*`**：`accounts`（系统初始化引导、员工生命周期、会话管理、Argon2id 密码哈希与二次提权 Bearer 令牌）、`pats`（`kr_pat_` 作用域个人访问令牌）、`rbac`（管理台与工作区角色授权）、`profiles`、`verification`（TOTP / 邮箱双因素与通行密钥）、`invitations`、`federation`（OIDC / SAML 2.0 / LDAP / SCIM 2.0）。
- **`org/teams`**：带环路检测的层级部门与项目组树、级联 `ancestorTeamIds`、成员关系缓存与原子 `MembershipEpoch`。
- **`storage/blobs`**：SHA-256 内容寻址存储、批量秒传探测、单次与分片断点续传校验、密码学隔离的 `/storage/preview/{token}` 与 `/storage/download/{token}` 双流闸口、多存储池放置账本与两阶段孤儿对象回收。
- **`access/acl`**：空间/目录/单文件三级规则引擎、12 项原子权限、7 套内置可定制预设、显式拒绝优先、阻断父级继承、隐式路径穿越、Explain 诊断图与跨空间权限巡检。
- **`library/*`**：知识空间、稳定节点 ID 目录树、跨平台文件名碰撞防护、带乐观并发控制（`baseVersionNo`）的在线编辑、不可变版本历史与差异比对、非破坏性回滚、回收站、外链分享、签出锁与可插拔外置 Office 在线编辑会话（`officeedit`）。
- **`sync/desktop`**：桌面同步设备登记与吊销、按空间增量游标、剥离仅预览文件的 ACL 过滤清单、预分配上传授权的 `plan` 预检、支持 4 种冲突策略的原子批次 `commit` 及一键批次撤销。
- **`preview/renderer` 与 `integrations/docconverter`**：多引擎只读文档渲染（内置纯 Go、Gotenberg、无头 LibreOffice）、分页电子表格与幻灯片元数据接口、密级驱动的防下载水印光栅化及管理台冒烟诊断。
- **`site/*` 与 `realtime/gateway`**：存活与就绪探针、首次建站向导（`site/setup`）、多存储拓扑与在线迁移控制面（`site/storageadmin`）、动态运行时配置、审计哈希链查询验真、一致性加密备份、系统自更新与实时事件推送。

## 常用命令

在 Linux / WSL 环境的 `backend/` 目录下执行（跨引擎全量验证需准备测试用 MongoDB 8.0 副本集 `KANRI_TEST_MONGODB_URI` / `KANRI_TEST_MONGO_URI`、本地 `mongod` 及 PostgreSQL `KANRI_TEST_POSTGRES_DSN`）：

```sh
make prepare          # 同步工作区并校验/刷新全部 6 套静态发行选集
make test-l1          # 运行快速单元测试与静态架构守卫
make arch-static      # 运行全套架构边界、薄入口与命令存活静态守卫
make gate-auto        # 按 SPI 依赖图自动运行受影响扩展闭包测试
make surface-check    # 核验 HTTP 路由、OpenAPI、配置键、存储槽位与持久化字段锁
make doccheck         # 核验全仓 Markdown 目录规范、字符预算与链接锚点
make vet              # 跨 kernel、contracts、backend 三模块执行 go vet
make dev-db-up        # 启动本地可选的 MongoDB 8.0 测试副本集容器
make verify           # 执行全量测试、跨存储兼容矩阵与恢复演练
make release-host     # 编译当前宿主机架构的全部 5 个纯静态二进制至 backend/dist/
make dev-db-down      # 停止并清理本地测试数据库容器
```

## 文档

- [后端与全仓文档索引](docs/README.md)
- [开发与测试指南](docs/guides/development-and-testing.md)
- [运行维护与发布指南](docs/guides/operations-and-release.md)
