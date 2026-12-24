# 控制台架构总览

Kanri 管理控制台（`console/`）是面向系统初始化、员工与组织架构全生命周期、三平面权限（`Teams × RBAC × 细粒度 ACL`）、内容级 DLP 与防病毒隔离、审计哈希链与 SIEM 转发，以及 `/storage` 异构多存储拓扑在线热切与数据迁移的高密度治理工作台。

## 分层边界与契约真源

- **单一机器契约派生**：管理端接口路径与请求/响应模型以 `backend/extensions/catalog/serverfull/openapi.generated.json` 经 `pnpm run api:generate` 生成的 `src/lib/api-generated.d.ts` 为唯一结构真源，配合 `@tanstack/react-query` 统一管理服务端查询缓存与变更失效，`stores/` 仅承载会话提权凭据与纯客户端界面瞬态。
- **高敏 `RequireBearerOnly` 提权通道隔离**：常规只读与低风险管理请求通过管理员会话鉴权；触及存储拓扑切换、在线跨引擎数据迁移、信封密钥轮换、全站会话强退、审计导出及硬删除等 `RequireBearerOnly` 接口时，统一经 `ElevatedBearerBar` 管理的短周期二次提权 Bearer 令牌发起。提权令牌失效（`401`）仅唤起原位 Step-Up 二次认证续接，不清空管理员基础登录会话。
- **URL 可还原现场与十万级远程分页**：用户目录、审计日志、空间治理、外链审查与后台任务队列将搜索词、部门子树开关、角色/状态过滤、排序字段与分页参数双向编码于 `@tanstack/react-router` URL 查询状态中，支持刷新还原、浏览器前进/后退与排障链接直达。

## 核心治理工作台域

| 治理域 | 核心职责 |
|---|---|
| **初始化与站点运行配置** | `/setup` 首次引导向导（Setup Token 校验、默认三库 SQLite 拓扑与首任超级管理员创建）及全站品牌、门户、登录 MFA、预览与 Office 编辑策略热配置。 |
| **身份联邦、组织树与员工生命周期** | OIDC / SAML 2.0 / LDAP / SCIM 2.0 目录同步、CSV 批量导入、拖拽部门汇报线树、软删除回收站、五步资产交接离职（Offboarding）与账号纪念化。 |
| **三平面授权中心（Teams × RBAC × ACL）** | 组织/部门最大权限边界（SCP）、管理台与工作区统一 RBAC 角色模板，以及空间/目录/单文件 12 项原子能力 ACL 树与 Explain 决策链路可视化。 |
| **异构多存储拓扑与在线迁移（`/storage`）** | `config`、`data`、`audit`、`jobs`、`cache`、`blob`、`pubsub` 角色与单域覆盖绑定、连通性探针、五层容量对账、`blobGroups`/`datastoreGroups` 编排及带写围栏与进度回滚门控的跨引擎在线数据流转作业。 |
| **合规、DLP、防篡改审计与可观测性** | 密级标签、下载/同步 CIDR 策略测试、ClamAV/ICAP 隔离区处置、法定保留（Legal Hold/WORM）、SHA-256 审计哈希链在线验真、SIEM 流转发、集群探针遥测、一致性加密备份与 Ed25519 签名自更新。 |
