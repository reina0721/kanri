# Kanri Web 管理控制台功能清单（已实现）

管理控制台（`console/`）基于 React 19、TypeScript、TanStack Router/Query、Zustand、Recharts、`@dnd-kit/core` 与 PapaParse 构建，支持 5 种界面语言（`en`、`zh-Hans`、`zh-Hant`、`ja`、`ko`，源码静态用键和五语词库对齐校验）与基于 `GET /api/v1/me/permissions` 的侧边栏分权裁切。

---

## 1. 首次部署引导与站点初始化

- [x] **首次启动初始化向导（`/bootstrap`、`/setup`）**
  - 登录守卫与登录页自动探测 `GET /api/v1/auth/bootstrap/status`；配置完成且尚未初始化时自动跳转至 `/bootstrap`，初始化完成后隐藏引导入口。
  - `/bootstrap` 提供两步引导：创建首位 `super_admin` 账号（`POST /api/v1/auth/bootstrap`）并配置 `site.branding` 站点名称、公网访问地址、默认语言与支持邮箱；`/setup` 同步支持在首启配置中填写站点品牌信息并持久化至运行配置。
  - 登录页、侧栏、浏览器标题和图标采用公开站点品牌，保存与回滚配置后重新获取。已有语言偏好优先于站点默认语言。品牌保存失败时，初始化向导保留开户结果并提供品牌配置入口。

## 2. 员工账号、组织架构与资料空间治理

- [x] **员工账号全生命周期管理（`/users`）**
  - 支持按状态（全部 / 正常 / 禁言 / 封禁 / 锁定）与关键词（姓名、用户名、邮箱）检索与分页，展示账号状态、锁定状态、限制原因与角色标签。
  - 支持单个创建与 RFC-4180 CSV 批量导入（`papaparse` 解析、下载模板、校验预览、受 `security.login.adminBatchImportMaxRows` 动态行数限制、执行进度与失败行 CSV 导出）。
  - 员工详情抽屉涵盖资料编辑、管理员重置密码（默认下线策略读取 `security.login.adminPasswordResetRevokeSessions`）、解除登录锁定、活跃会话列表与强制全部下线、个人访问令牌（PAT）查看与单条/全部吊销、团队归属与直授 ACL 规则查看。
  - 超级管理员核验员工身份后，可在安全页提权并确认重置其两步验证。请求携带幂等标识，服务端撤销会话并记录审计。 [员工详情](../../../console/src/features/users/user-detail-sheet.tsx)
  - 5 步离职安全回收向导（无 `window.confirm`）：封禁账号并吊销全量会话 → 移出全部部门/项目组 → 吊销桌面同步设备（可选远程擦除）→ 吊销全部 PAT → 清空跨空间直授 ACL 规则。
- [x] **组织架构树与团队治理（`/teams`）**
  - 基于 `@dnd-kit/core` 的多级部门（`department`）与项目组（`group`）拖拽调级树，支持拖入顶部区域提升为根节点，前后端均校验防成环。
  - 支持编辑团队名称/Slug/类型/描述/上级、确认删除、内联切换成员角色（`member`/`manager`/`owner`）以及批量添加与批量移除成员（`POST /api/v1/admin/teams/{teamId}/members/batch`）。
- [x] **资料空间治理（`/spaces`）**
  - 全局空间列表（按活跃/已归档筛选与检索），展示归属部门、创建者、修订号、文件/目录计数（`fileCount` / `folderCount`）、容量占用与配额进度条、安全策略标签。
  - 支持新建与编辑空间（归属部门、回收站保留天数、单文件大小上限、配额上限与预警阈值、防泄密动态水印开关与变量模板实时预览）、归档与取消归档（`POST /api/v1/spaces/{spaceId}/unarchive`）。

## 3. 细粒度权限中心、桌面同步、RBAC 与审计日志

- [x] **细粒度权限矩阵、策略模板与权限解释（`/acl`）**
  - 权限模板工厂展示 7 套只读内置模板（带锁定标识），支持新建、编辑（`PATCH /api/v1/admin/acl/presets/{presetId}`）与删除自定义模板。
  - 多级目录树懒加载浏览器支持定位任意空间根、子目录或文件，配置节点继承阻断、审批要求、二次验证（Step-Up 2FA）与允许 IP CIDR（`GET/PUT /api/v1/spaces/{spaceId}/nodes/{nodeId}/acl/policy`），并支持编辑与删除 ACL 规则。
  - 权限解释图谱（`ExplainGraph`）可视化展示空间根到目标节点的继承链路、继承阻断屏障、生效能力、命中的显式拒绝/允许规则以及被阻断的上级规则。
- [x] **员工跨空间权限审计视图（`/acl` Audit 标签页）**
  - 选择任意员工查看其可访问空间与全公司直授 ACL 规则，支持单条即时撤销或经确认后一键清空全部直授规则。
- [x] **桌面同步终端管控台（`/sync-clients`）**
  - 支持按员工、平台与是否包含已吊销设备筛选，展示所属员工、设备形态/OS/架构/客户端版本、挂载空间与每空间同步游标进度（`Rev #cursor / #head` 及落后计数）、最近 IP 与远程擦除待执行标记。
  - 支持经二次确认执行远程吊销（`DELETE /api/v1/admin/sync/clients/{clientId}`）与远程擦除（`POST /api/v1/admin/sync/clients/{clientId}/remote-wipe`）。
- [x] **控制台 RBAC 分权管理（`/rbac`）**
  - 覆盖全部后端 `admin.*` 权限码（含任务、集群与数据维护权限组）的 5 语种说明与分组绑定；内置 `super_admin` 角色前后端双重保护。
  - 提供一键套用二级管理员角色模板（组织与员工、空间与 ACL、安全审计、存储与运维）以及角色元信息编辑（`PATCH /api/v1/admin/rbac/roles/{roleId}`）。
- [x] **合规审计日志中心（`/audit-logs`）**
  - 受 Sudo 提权会话（`ElevatedBearerBar`）保护；支持按员工主体、动作建议、对象类型与 ID（`space:`/`team:`/`node:` 等前缀哈希）、执行结果、时间范围检索与分页。
  - 支持 `csv` / `json` / `ndjson` 合规导出下载，并展示服务端返回的记录数（`X-Export-Count`）与防篡改校验摘要（`X-Export-SHA256`）。

## 4. 存储拓扑、容量与 GC、运行配置与系统运维

- [x] **异构多存储拓扑、单节点遥测、多池协作与统一数据流转（`/storage`）**
  - 物理存储池卡片独立展示「连通健康」与「生命周期角色」徽标（`idle`/`active`/`replica`/`syncing`/`migrating`/`draining`）、软预算配置（GB）、一键「克隆配置」及滑出式「节点遥测与运维抽屉」（物理/预算容量水位、进程内实时 I/O 吞吐与熔断状态、Recharts 5 层对象构成、立即盘点、租约安全孤儿清理，以及 Datastore/Cache/PubSub 引擎统计）。
  - 新增「数据流转与多池协作」页签：支持多池 `blobGroups` 编排（单活 / 主备异步复制与故障转移 / 迁移只读回退）、9 类数据流转向导（Blob 增量克隆/在线迁移/副本同步/坏块自愈/冷热分层、Datastore 脱敏快照克隆与 `TxPartners` 预警/在线迁移、Cache/PubSub 无重启切换）、干跑预检与任务暂停/继续/切流/回滚/取消控制。
  - 后台任务控制面板支持取消运行中/待执行任务（`POST /api/v1/admin/jobs/{jobId}/cancel`）与失败/死信任务重试（`POST /api/v1/admin/jobs/{jobId}/retry`）。
- [x] **全量 OpenAPI 契约类型生成、安全修复与协调备份（`/acl`, `/sync-clients`, `/rbac`, `/system`）**
  - 接入全量后端 OpenAPI 3.1 → TypeScript 类型生成与漂移门禁（`pnpm run api:check`）；修复提权 Bearer 401 误触整站登出、Sudo 锁定清空密钥明文、空权限侧栏兜底放行、员工详情页 PAT/团队/会话/重置密码 DTO 契约漂移、规则到期本地时区偏移，并补齐 `/acl` Step-Up 2FA 弹窗与继承生效策略（`effective`）展示。
  - 基础设施工单重配补齐 PostgreSQL 选项；同步设备筛选补齐 `iOS` / `Android`；RBAC 字典与 5 语种补全 `admin.dlp.*`、`admin.search.*`、`admin.webhooks.*`、`admin.teams.read` 等权限标签。
  - 数据维护面板新增「跨库一致性协调备份」卡片，支持按 `system.backup` 策略创建备份、查看工件明细与执行恢复完整性校验（SHA-256）。
- [x] **对象存储容量与垃圾回收监控面板（`/storage` Capacity & GC 标签页）**
  - 展示全局 CAS 物理去重占用、逻辑/回收站/历史版本容量、去重比、待回收孤儿 Blob 指标（`GET /api/v1/admin/storage/gc-stats`）与 Recharts 部门容量对比柱状图，并在首页仪表盘（`/`）汇总呈现。
  - 支持手动触发容量校准（`POST /api/v1/admin/storage/usage/reconcile`）、查看与即时触发后台定时清理任务（`blobs.gc-sweep`、`spaces.trash-purge`、`spaces.usage-reconcile`）及分页查阅任务结构化执行摘要。
- [x] **运行时配置、邮件测试、搜索索引与邀请码中心（`/system`）**
  - 按模块分组（`site`、`security`、`identity`、`storage`、`mail`、`search`、`sync`、`system`）渲染 Schema 表单、字符串列表标签编辑器、PAT 作用域多选器与版本历史回滚。
  - 在 `mail.delivery` 命名空间内嵌 Sudo 测试发信工具（`POST /api/v1/admin/mail/test`）；在 `search.engine` 内嵌索引状态查询与全量重建按钮。
  - 邀请码管理页签支持按状态筛选、搜索、分页、受 `identity.invitations.adminBatchMaxCount` 约束的批量生成与一键复制、详情检视及作废。
- [x] **密钥状态、集群健康/节点监控与系统在线升级（`/system`）**
  - 密钥状态页签在 Sudo 解锁后展示托管服务商与轮换元数据表，未配置 AWS Secrets Manager 时平滑回退本地环境模式并显示 `STORAGE_SIGNING_SECRET` 就绪状态。
  - 集群与探针页签展示 `/healthz`、`/readyz` 状态、各底层探针延迟明细（`GET /api/v1/admin/cluster/health`）与多节点心跳注册表（`GET /api/v1/admin/cluster/nodes`，同步在仪表盘显示在线节点汇总）。
  - 系统更新页签支持自定义更新源验证、版本检查、预下载与托管模式升级/回滚。
- [x] **数据维护中心与统一诊断报告（`/system` Data Maintenance 标签页）**
  - 提供「1. 巡检（Inspect）→ 2. 干跑预演（Plan）→ 3. 高权应用（Apply，强制 Sudo 会话与确认弹窗）→ 4. 校验（Verify）」与留存报告（Retention）流程，展示检查点租约状态。
  - 统一检索、筛选（按模式与 `cli`/`console` 来源）、在线查看与下载 `cmd/data-maintenance` CLI 和控制台生成的持久化诊断报告。
