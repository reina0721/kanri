# Kanri Web 管理控制台功能清单（已实现）

管理控制台（`console/`）基于 React 19、TypeScript、TanStack Router/Query、Zustand、Recharts、`@dnd-kit/core`、`hash-wasm`、`p-limit` 与 PapaParse 构建，支持 5 种界面语言（`en`、`zh-Hans`、`zh-Hant`、`ja`、`ko`，源码静态用键和五语词库 100% 对齐校验）、4 大领域侧边栏分组（概览与组织目录 / 内容与协作 / 安全与合规 / 平台与基础设施）、基于单真源 `ROUTE_PERMISSIONS` 的路由级 403 门禁与全局 `MutationCache` 401 会话失效保护。

---

## 1. 首次部署引导与站点初始化

- [x] **首次启动初始化向导（`/bootstrap`、`/setup`）**
  - 登录守卫与登录页自动探测 `GET /api/v1/auth/bootstrap/status`；配置完成且尚未初始化时自动跳转至 `/bootstrap`，初始化完成后隐藏引导入口。
  - `/bootstrap` 提供两步引导：创建首位 `super_admin` 账号（`POST /api/v1/auth/bootstrap`）并配置 `site.branding` 站点名称、公网访问地址、默认语言与支持邮箱；`/setup` 同步支持在首启配置中填写站点品牌信息并持久化至运行配置。
  - 登录页、侧栏、浏览器标题和图标采用公开站点品牌，保存与回滚配置后重新获取。已有语言偏好优先于站点默认语言。品牌保存失败时，初始化向导保留开户结果并提供品牌配置入口。

## 2. 员工账号、组织架构与资料空间治理

- [x] **员工账号全生命周期治理、回收站批量运维、删前影响评估与资产交接（`/users`、`/sign-in`）**
  - URL 查询参数持久化筛选、排序与分页（`validateSearch`），支持全状态筛选（含 `deactivating` / `anonymized` / 回收站 `soft_deleted`）、组织/部门远程筛选（含「包含子部门」开关）、角色筛选、注册时间区间预设（7/30/90 天）、每页条数切换（20/50/100）、骨架屏加载、错误重试横幅、全量按钮 RBAC 显隐门禁、主表隐藏裸 UUID 并本地化内置角色标签与 Radix `Select`/`Checkbox`/`DropdownMenu` 规范化交互。
  - 回收站专属视图：顶部呈现 `RecycleBinBanner`（已删总数、已到期、7 天内到期、保留策略徽标、直达 `/system?namespace=security.login` 配置入口及 Sudo + `PURGE EXPIRED` 一键清空已到期弹窗）；表格切换「删除时间」与「计划清除倒计时」可排序列；切换回收站与在册视图自动隔离勾选集；上下文感知浮动批量栏在回收站模式提供 **批量恢复**（`bulk-restore`）与 **批量彻底删除**（`BulkPurgeDialog`：聚合 `DeleteImpactCard` + Sudo 提权 + `PURGE <N>` 确认词 + `adminBatchPurgeMaxUsers` 动态上限校验）。
  - 在册视图浮动批量栏提供批量分配角色、**批量分配组织/部门**（`BulkTeamsDialog`：`add`/`replace`/`remove` + 角色）、批量封禁/禁言（支持时长选择）/解封/解锁、Sudo 批量强制下线、批量软删除与防公式注入 CSV 导出；所有批量操作出现部分失败时弹出可操作 `BulkOpResultDialog` 明细表并支持「仅选中失败行重试」。
  - 支持单个创建（可选多选组织/部门、CSPRNG 合规随机密码生成器与复制、`mustChangePassword` 勾选默认跟随 `requirePasswordChangeOnAdminCreate`、关闭自动重置草稿）与 `p-limit(5)` 并发 RFC-4180 CSV 批量导入（支持 `mustChangePassword` 列、前置 `requireTeamOnAdminCreate` 校验、失败行导出脱敏密码）。
  - 员工详情抽屉（`UserDetailSheet`）实时拉取 `GET /api/v1/admin/users/{uid}`，集成资料编辑、管理员重置密码、Sudo 修改账号邮箱、活跃会话单条/全部注销、内嵌 `DeleteImpactCard`（含 `directReports` 直属下级与 `leadTeams` 负责部门风险预警）与资产交接弹窗、**汇报线与主部门编辑 + 下属清单 + 一键交接直属下级**、**直授 RBAC 角色（含作用域/有效期）vs 团队继承角色分离展示 + 一键跳转 RBAC Explain 诊断**、**内嵌 L3 空间文档实效权限模拟器（含 Org SCP 天花板拦截与直达 `/acl`）**、归档纪念保护、软删除/恢复/Sudo 硬删除、两步验证重置、PAT 吊销、组织维护与 ACL 审计。 [员工详情](../../../console/src/features/users/user-detail-sheet.tsx)
  - 升级版离职安全回收向导（`OffboardDialog`）：前置展示 `DeleteImpactCard`、本地化默认原因、支持可选资产交接步骤、可选终态软删除入回收站步骤与「仅重试失败步骤」。
  - 控制台登录页（`SignInPage`）完整承接 `403 accounts.password_change_required` 强制改密内联表单。
- [x] **组织架构树、汇报线与团队权限治理（`/teams`）**
  - URL 查询参数持久化（`teamId`、`tab`），基于 `@dnd-kit/core` 的可搜索、可折叠/展开多级组织（`organization`）、部门（`department`）与项目组（`group`）拖拽调级树，支持展示部门负责人王冠与 Org SCP 天花板徽标，修复详情头部组织类型徽标误标。
  - 右侧升级为四标签页治理面板：**成员列表**（水合员工姓名/用户名/邮箱/UID、按姓名邮箱搜索、「包含子部门成员」切换、Radix `Select`/`Checkbox` 批量与行内角色管理）、**RBAC 角色绑定**（直绑与上级继承角色列表、防提权保护警示横幅、新增/解除团队绑定与 Org SCP 显式拒绝模式编辑器）、**汇报线与负责人**（指定/清除部门负责人）及 **ACL 空间授权**（展示归属/联合共治空间清单、水合 `spaceName` 与本地化 12 项原子能力并直达 `/acl?spaceId=...`）；删除确认弹窗前置拉取 `delete-impact` 展示子部门/成员/RBAC 绑定/ACL 规则及归属/共治空间影响面，按策略提示上移或阻断删除。
- [x] **资料空间、无主健康巡检、跨部门共治建库、OpenCloud 风格成员与权限抽屉、蓝图、全局模板与结构化属性治理（`/spaces`）**
  - 拆分为“空间列表 / 空间蓝图 / 全局文档模板”多标签页；顶部集成无主/治理预警提示条（对接 `GET /api/v1/admin/spaces/governance-summary` 并支持一键筛选待关注空间）及 URL 双向同步的状态/归属类型/健康度筛选器；空间列表展示水合的主归属与跨部门共治部门徽标、创建人真实姓名（离职账号友好脱敏，彻底告别裸 UUID）、全员开放徽标、无主/预警健康态徽标、容量配额进度条与防裁切操作列（成员与权限 + 编辑 + 属性 + 移交负责人/归档下拉菜单）。
  - 建库与编辑采用正交两区表单：**1. 归属与管理权**（部门专属 / 跨部门共治多选 / 独立空间风险提示，编辑支持选择 `syncDepartmentAcl` 策略）与 **2. 初始开放与可见范围**（全员开放 `none`/`viewer`/`reader` 及额外协作部门授权），并支持单空间「移交负责人」弹窗（仅限在职账号）。
  - 每行「成员与权限」滑出抽屉（`SpaceAccessDrawer`）集中展示主归属与跨部门共治横幅、治理健康异常告警、全员开放快捷开关（直写 `all_users` 根规则）、默认纯 Allow「仅在线查看（推荐）」快速授权表单、实时团队作用域预览、广域显式拒绝冲突预警条、折叠高级选项、现有规则列表与内嵌 5 秒权限诊断器。
  - 新建与编辑空间支持选择空间蓝图与默认文档密级标签（`defaultSensitivityLabelId`）、配置下载流强制水印（`watermarkOnDownload`）、回收站保留天数、单文件上限、配额与预警阈值、防泄密水印模板预览以及归档/取消归档；空间列表采用远程搜索分页，行内提供结构化属性模式编辑抽屉。
  - 集中维护企业级空间蓝图（预设初始目录、种子文档、属性字段与默认策略，支持拖入 `.md`/`.txt` 填充种子文档正文）与组织级标准文档模板（支持拖入 `.md`/`.txt` 自动加载模板内容）。
- [x] **用户意见反馈工单处理工作台（`/feedback`）**
  - 受 `admin.feedback.read` / `admin.feedback.write` 权限管控，提供待处理/评估中/处理中/已解决/未分配 5 卡实时 KPI 摘要栏、URL 双向同步多维筛选（状态、分类、优先级、负责人、关键词、排序）、真实总数分页（`meta.page.total`）、多选批量改状态与带 `ConfirmDialog` 二次确认的批量/单条删除。
  - 滑出式工单详情抽屉（`FeedbackDetailSheet`）展示提交人信息、解决备注（`resolutionNote`）、最后回复时间（`lastReplyAt`）、状态/优先级/标签治理、可折叠的脱敏环境诊断 JSON（带一键复制）、安全短时令牌附件画廊（图片灯箱预览与受控下载）以及完整沟通时间轴；回复框支持在「公开回复」与「仅管理员可见内部备注」间切换，并基于 `hash-wasm` + `p-limit`（兼容局域网纯 HTTP）提供拖拽与 `Ctrl+V` 截图附件上传。
- [x] **组织级运营洞察、安全态势与全组织会话治理仪表盘（`/`）**
  - 汇总呈现待处理意见反馈数（`openFeedbackCount`，具备 `admin.feedback.read` 权限时直达 `/feedback?status=open`）、公开外链数、全员与管理员 MFA 覆盖率、活跃会话数、锁定账号数以及跨空间待审/超时升级审批概况。
  - 提供 `7d`/`30d`/`90d` Recharts 交互图表（每日存储容量增长面积图、组织 DAU/MAU 活跃折线图、登录失败与锁定趋势柱状图）与热门空间/文档排行表。
  - 集成受 Sudo 提权保护的全组织活跃会话治理抽屉（`ActiveSessionsSheet`），支持按账号/国家/受信任状态筛选、单条吊销与批量强制下线（自动保护当前管理员会话）。

## 3. 细粒度权限中心、桌面同步、RBAC 与审计日志

- [x] **细粒度权限矩阵、策略模板、三平面融合治理与权限解释（`/acl`）**
  - 与 `/teams`、`/rbac` 统一归入连贯导航序列并共享紧凑默认单行可折叠三平面导览条（`<AccessModelBanner />`：L1 组织 → L2 RBAC → L3 ACL，修复第 3 张卡片右侧溢截与顶栏吸顶穿透重叠）；支持 URL 参数（`tab`/`spaceId`/`nodeId`/`accountId`）双向深链同步；权限模板工厂展示 8 套只读内置模板（新增默认纯 Allow「仅在线查看（推荐）」`viewer`，清晰区分显式拒绝「强制禁止下载」`online_viewer`，带锁定标识），支持新建、编辑（`PATCH /api/v1/admin/acl/presets/{presetId}`）与删除自定义模板。
  - 支持四类主语授权（员工 `user`、部门/团队 `team` 含职级范围 `any`/`manager_and_above`/`owner_only` 与「包含子部门」开关及实时人类可读生效范围预览、RBAC 角色 `role`、全体登录员工 `all_users`）、广域显式拒绝冲突实时预警与显式标注「过期时间（可选）」的新建/编辑有效期表单；根目录选中时展示空间级归属与成员权限治理摘要卡（替代失效目录策略占位），多级目录树懒加载浏览器支持配置节点继承阻断、审批要求、二次验证与允许 IP CIDR；全站五语种统一术语（部门所有者/部门管理员/普通成员、审批主管、空间/目录管理员与响应式无方向措辞）。
  - 权限解释图谱（`ExplainGraph`）可视化展示继承链路、继承阻断屏障、生效能力、平台超管覆写与归属部门负责人兜底徽标、被 Org SCP 安全天花板拦截的能力明细（`blockedByOrgCeilings`），以及命中的允许/拒绝/被阻断规则。
- [x] **员工跨空间权限审计视图（`/acl` Audit 标签页）**
  - 选择任意员工查看其可访问空间与全公司直授 ACL 规则，支持单条即时撤销或经确认后一键清空全部直授规则。
- [x] **桌面同步终端管控台（`/sync-clients`）**
  - 支持按员工、平台与是否包含已吊销设备筛选，表格支持横向防裁切滚动，展示水合后的所属员工姓名/用户名（`accountName`/`accountUsername`）、去重后的平台/OS/架构/客户端版本、挂载空间名称徽标（`spaceNames`）与每空间同步游标进度（`Rev #cursor / #head` 及落后计数）、最近 IP 与远程擦除待执行标记；顶部策略摘要卡实时展示最低客户端版本、本地化擦除策略/更新通道/按需拉取徽标与直达 `/system?namespace=sync.clients` 的入口，且五语种完整覆盖 `sync.clients` 全部 35 项运行期热配字段（含 `desktopDownloadUrl`）。
  - 支持经二次确认执行远程吊销（`DELETE /api/v1/admin/sync/clients/{clientId}`）与远程擦除（`POST /api/v1/admin/sync/clients/{clientId}/remote-wipe`）。
- [x] **统一后台与工作区 RBAC 分权管理、团队绑定矩阵与权限诊断（`/rbac`）**
  - URL 查询参数持久化（`tab`、`explainUid`、`explainPerm`），在开启 `security.rbac.requireElevatedBearerForRbacMutations` 时自动浮现 `ElevatedBearerBar` 提权保护条；拆分为四标签页：**角色管理**（后端托管模板一键套用、父角色 DAG 继承勾选、直授+继承权限计数、已分配用户数/绑定团队数统计、可搜索的权限绑定弹窗含父角色只读继承徽标、滑出式角色归属反查抽屉 `RoleAssignmentsSheet` 含直授员工/团队绑定/关联空间 ACL 三页签及删前跨领域影响预警）、**团队角色绑定**（全组织筛选与增删改绑定矩阵，支持子部门传递、团队职级过滤、四类委派作用域与过期时间）、**权限目录** 与 **权限诊断 (Explain)**（按员工与可选权限码透视允许/拒绝结论、直接/团队/继承来源链、Org SCP 拦截、已过期授权与 SoD 互斥冲突）；`/teams` Org SCP 编辑器提供 `acl:download`/`acl:share`/`acl:delete`/`acl:*`/`admin.*` 快捷红线芯片，`/system` 将 `access.acl` 纳入安全配置分组。
- [x] **合规审计日志、哈希链核验与 SIEM 转发中心（`/audit-logs`）**
  - 受 Sudo 提权会话（`ElevatedBearerBar`）保护；拆分为“审计检索”与“SIEM 实时转发”双标签页。
  - 审计检索支持输入任意主体 ID、扩展安全动作建议、最高 10 万条 `csv`/`json`/`ndjson` 合规导出（校验 `X-Export-Count` 与 `X-Export-SHA256`）、行详情抽屉（完整元数据与 `chainStream`/`chainSeq`/`prevHash`/`entryHash` 链式摘要）以及按时间窗口执行防篡改哈希链完整性核验弹窗。
  - SIEM 实时转发支持配置 Syslog RFC 5424、CEF、HMAC Webhook 与 S3 归档目标，提供连通性测试、投递游标与健康状态监控，以及死信队列（DLQ）查看与一键重试。
- [x] **深度合规治理、文档密级标签与合规复审报告导出（`/compliance`）**
  - 受 `admin.retention.read` / `admin.retention.write` 权限与 Sudo 提权保护；提供分页法定保留（Legal Hold）案件管理、WORM 留存策略管理（治理模式与不可逆合规模式强警示及缩短/禁用防护）。
  - 新增「文档密级标签」页签：维护组织级密级字典（标识、名称、色标、等级权重、启停状态及自动水印、禁止公开/全部外链、下载二次验证、禁止下载与允许 CIDR 校验联动策略）。
  - 新增「合规态势与复审报告」页签：呈现全库 MFA 覆盖率、法定保留/WORM、受保护目录、有效外链与待复审文档态势卡片，并支持 Sudo 提权按空间/模块/时间窗口导出 JSON 或 CSV 合规与定期权限复审报告（展示 `X-Export-Count` 与 `X-Export-SHA256` 校验摘要）。
- [x] **Webhook 管理中心（全局与空间级，`/webhooks`）**
  - 拆分全局 Webhook 与空间 Webhook（通过远程搜索分页选择器切换空间）双视图，支持订阅增删改、通配事件矩阵勾选（`node.*`/`space.*`/`approval.*`/`comment.*`/`share.*`/`lock.*`/`*`）、带二次确认的密钥轮换与一次性明文复制、连通性测试、按状态/事件筛选的投递日志载荷检视及失败重投。
- [x] **跨空间分享外链治理中心（`/shares`）**
  - 从仪表盘公开外链 KPI 卡直达，支持按空间、创建人、访问范围（公开/内部）、密码保护、状态（有效/过期/已撤销）、最小浏览次数与防抖关键词筛选，支持多选批量紧急撤销与单条紧急撤销（均配二次确认弹窗）。
- [x] **企业身份联邦、目录同步与注册策略配置台（`/identity`）**
  - 提供多标签治理界面：SSO / IdP 提供商配置向导（支持飞书、钉钉、企业微信、Okta、Entra ID、Keycloak、Google Workspace 一键预设，涵盖 OIDC、SAML 2.0、LDAP/AD 表单、强制 SSO 策略、JIT 自动建号、角色/部门映射及连通性测试）、LDAP/SCIM 2.0 目录同步与令牌/同步日志管理、受控外部访客账号管理、OAuth 2.0 客户端凭证服务账号管理（含一次性密钥生成展示与吊销）。
  - 集成自助注册策略配置（`open` / `invite` / `quiz` / `closed`）与入站测验题库管理界面（对接 `GET/PUT /api/v1/admin/auth/registration-policy` 与 `/api/v1/admin/auth/entrance-quiz`）。
- [x] **专属 DLP 安全策略、内容扫描与防病毒隔离中心（`/dlp`）**
  - 升级为五标签治理页，并在页头实时展示当前会话客户端 IP、下载/同步 IP 放行判定与活跃 Step-Up 授权状态（`GET /api/v1/security/dlp/status`）：IP 访问策略、受保护目录清单、实时 IP 策略测试器、内容级 DLP 正文扫描（动态开关、检测规则、处置动作与扫描命中事件分页表）以及上传防病毒与隔离区治理（ClamAV/ICAP 探活、隔离对象清单及二次确认后的放行或彻底清除操作）。
- [x] **AI 知识引擎管理台（`/ai`）**
  - 展示 AI 知识引擎运行状态、向量索引统计与配额配置，提供 OpenAI / Ollama / vLLM 端点与 Qdrant 外部向量库热配置、连通性探活测试、按空间启用白名单、发送前 PII 脱敏开关与全库/指定空间重建索引触发入口。
- [x] **跨空间审批监管与文档锁管控台（`/governance`）**
  - 从仪表盘审批 KPI 卡直达；审批监管页签提供待审/超时/升级 KPI、跨空间筛选分页队列、行级红绿 Diff 查看、催办提醒（优雅处理冷却期限制）与远程搜索委派转交；活跃文档锁页签支持按空间、持锁人与锁类型筛选及带理由的管理员强制解锁。

## 4. 存储拓扑、容量与 GC、运行配置与系统运维

- [x] **异构多存储拓扑、单节点遥测、多池协作与统一数据流转（`/storage`）**
  - 物理存储池卡片独立展示「连通健康」与「生命周期角色」徽标（`idle`/`active`/`replica`/`syncing`/`migrating`/`draining`）、软预算配置（`budgetBytes`/`warnThresholdPct`/`critThresholdPct` 直存顶层并恢复卡片容量水位条）、一键「克隆配置」及滑出式「节点遥测与运维抽屉」（物理/预算容量水位与诚实本地磁盘分离、进程内实时 I/O 吞吐与熔断状态、Recharts 5 层对象构成、立即盘点、租约安全孤儿清理，以及完整五语本地化的 Datastore/Cache/PubSub 引擎统计）；`BindingsPanel` 与 `TopologyGraph` 支持直接绑定并可视化 `BlobGroups` 与 `DatastoreGroups`（移除 `pubsub` 误标需重启徽标）。
  - 新增「数据流转与多池协作」页签：支持多池 `blobGroups` 编排（单活 / 主备异步复制与故障转移 / 迁移只读回退）、**`datastoreGroups` 读写分离与温备灾备组管理**（主库 / 只读副本 / 温备同步周期 / 一键提升备库 `promote-standby` 配 Sudo 与 `ConfirmDialog`）、10 类数据流转向导（含 `datastore_standby_sync` 温备同步；`blob_replica_sync`/`datastore_standby_sync` 自动隐藏无关源/目标选择器；`blob_tier_rebalance` 开放 `deleteSourceAfter`；非空目标弹出 `targetHasData` 警示与显式 `overwriteTarget` 开关；支持 `owners`/`maxIOPS`/`concurrency` 高级选项）、干跑预检、覆盖全 12 种 `MobilityJobStatus` 生命周期状态与 7 态活跃轮询、基于后端 `can*` 控制位与 `rollbackRoles` 的精准操作门禁、内联 Sudo 解锁提示，以及带完整 `errorMessage` 一键复制与 `sourceHashes`/`targetHashes` 校验对比表的任务详情弹窗。
  - 后台任务控制面板支持取消运行中/待执行任务（`POST /api/v1/admin/jobs/{jobId}/cancel`）与失败/死信任务重试（`POST /api/v1/admin/jobs/{jobId}/retry`）。
- [x] **全量 OpenAPI 契约类型生成、安全修复、写权限全覆盖与包体优化（`/acl`, `/sync-clients`, `/rbac`, `/system` 等）**
  - 接入全量后端 OpenAPI 3.1 → TypeScript 类型生成与漂移门禁（`pnpm run api:check`）；修复提权 Bearer 401 误触整站登出、全局 401 去重与 `/sign-in?redirect=` 保留、移除 `queryKey` 令牌明文、Sudo 锁定清空密钥明文、空权限侧栏兜底放行、`/system`/`/teams`/`/sync-clients`/`/users`/`/rbac` DTO 契约漂移、全站 10+ 页面写操作 RBAC 门禁与 4 处高危操作 `ConfirmDialog`、6 处诚实加载/错误态、11 个路由 URL `validateSearch` 同步、非活跃语言包按需懒加载与 `manualChunks` 分包，并清理 27 个模板死文件（`knip` 零死文件）。
  - 基础设施工单重配补齐 PostgreSQL 选项；同步设备筛选补齐 `iOS` / `Android`；RBAC 字典与 5 语种补全 `admin.dlp.*`、`admin.search.*`、`admin.webhooks.*`、`admin.teams.read`、`admin.ai.*` 与 `admin.identity.*` 权限标签与分组；员工离职向导与删除影响卡区分名下独立空间、部门空间与唯一负责部门，默认仅移交独立空间并在清权后展示可能无主空间一键直达链接。
  - 数据维护面板新增「跨库一致性协调备份」卡片，支持按 `system.backup` 策略创建备份、查看工件明细与执行恢复完整性校验（SHA-256）。
- [x] **对象存储容量增长、静态加密与垃圾回收监控（`/storage`）**
  - 展示全局 CAS 物理去重占用、逻辑/回收站/历史版本容量、去重比、待回收孤儿 Blob 指标（`GET /api/v1/admin/storage/gc-stats`）、部门容量对比柱状图与 `7d`/`30d`/`90d` 每日存储容量增长曲线。
  - 物理存储池表单补齐 S3 服务端加密（`none` / `sse-s3` / `sse-kms` 与 `sseKmsKeyId`）及本地对象存储静态加密（`encryptAtRest`）配置；支持手动触发容量校准、定时清理任务管理与结构化摘要查阅。
- [x] **运行时配置、搜索/预览/OCR/推送诊断中心与邀请码中心（`/system`）**
  - 按全量结构化分组（`site`、`security`、`identity`、`library`、`collab`、`storage`、`mail`、`search`、`preview`、`ai`、`notifications`、`push`、`realtime`、`sync`、`audit`、`integrations`、`system`）渲染带人类可读五语种字段标题/说明/枚举选项的 Schema 表单（**全量 38 个命名空间、475 项字段与 39 组枚举选项五语种 100% 覆盖**，加载失败时禁用保存防覆盖，支持 `float` `step="any"`、`TypeJSON` 编辑器、多行 `.p8`/JSON 密钥显隐文本域、`StringListEditor` IME 保护及 URL `?tab=`/`?namespace=` 双向同步）、带二次确认的版本历史回滚与分页历史；特性开关列表按页签按需加载，支持远程搜索分页、错误重试、带原因二次确认的急停开关，以及按用户白名单/黑名单（`allowUids`/`denyUids`）与角色白名单/黑名单（`allowRoles`/`denyRoles`）精准定向。
  - 新增「诊断中心」页签：展示结构化全文检索状态、按空间或全库重建索引与切换 Meilisearch/OpenSearch 前连通性探活；提供 Gotenberg 外部转换探活、OCR 引擎探活与服务端真实 PNG 水印样式实时预览器；提供 VAPID 密钥对一键生成、推送实测及飞书/钉钉/企业微信/Slack/Microsoft Teams 企业 IM 机器人通道管理与实发测试。
  - 邀请码管理页签支持按状态筛选、防抖搜索、分页、受 `identity.invitations.adminBatchMaxCount` 约束的批量生成与一键复制、详情检视及作废。
- [x] **大规模远程搜索分页、防抖检索与全量高危操作确认**
  - 全面封装 `RemoteEntityCombobox` 与 `RemoteMultiSelect`（`Popover` + `cmdk` + 防抖远程检索 + `hasMore` 翻页加载），消除 `/acl`、`/audit-logs`、`/spaces`、`/sync-clients`、`/teams`、`/rbac`、`/system`、`/compliance` 与员工离职回收向导中的 `pageSize: 100` 硬截断与下拉截断。
  - 为特性开关急停、配置回滚、角色模板覆盖、单条 ACL/PAT/团队成员删除、存储即时 GC/孤儿清理/流转切流与回滚、用户解封解锁等全部高危运维动作补齐 `ConfirmDialog` 二次确认。
- [x] **密钥状态、集群健康/节点监控与系统在线升级（`/system`）**
  - 密钥状态页签在 Sudo 解锁后展示多云密钥托管服务商、轮换元数据与静态加密密钥环状态（`enabled`、`activeKeyId`、`keyCount`、`source`），支持具备 `admin.secrets.write` 权限的管理员在确认后触发全库信封加密密钥轮换（`POST /api/v1/admin/secrets/rotate-envelopes`）并展示分域轮换统计。
  - 集群与探针页签展示 `/healthz`、`/readyz` 状态、各底层探针延迟明细（`GET /api/v1/admin/cluster/health`）与多节点心跳注册表（`GET /api/v1/admin/cluster/nodes`，同步在仪表盘显示在线节点汇总）。
  - 系统更新页签支持自定义更新源验证、版本检查、预下载与托管模式升级/回滚。
- [x] **数据维护中心与统一诊断报告（`/system` Data Maintenance 标签页）**
  - 提供「1. 巡检（Inspect）→ 2. 干跑预演（Plan）→ 3. 高权应用（Apply，强制 Sudo 会话与确认弹窗）→ 4. 校验（Verify）」与留存报告（Retention）流程，展示检查点租约状态。
  - 统一检索、筛选（按模式与 `cli`/`console` 来源）、在线查看与下载 `cmd/data-maintenance` CLI 和控制台生成的持久化诊断报告。
- [x] **Office 在线浏览策略中心、格式安全矩阵与转换诊断自检（`/system`、`/compliance`）**
  - 在运行时配置 `preview.renderer` 单元内嵌结构化热生效策略面板（`OfficePreviewPolicyCard`）：配置转换引擎路由策略（`external_preferred`/`external_required`/`libreoffice_cli`/`builtin_only`）、Gotenberg 电子表格横向/单页适配/原生书签大纲/PDF/A 与内嵌图降采样参数（`gotenbergImageMaxDpi`/`gotenbergImageQuality`）、本地无头 LibreOffice 路径、源文件体积上限与并发数。
  - 提供安全浏览与防泄密治理配置：客户端原生只读渲染策略（`disabled`/`download_allowed_only`/`always_with_overlay` 及安全风险警示）、水印交付模式（`watermarkDeliveryMode`：`tiered` / `server_always`）、电子表格行列/分页上限、`preview_only` 隐藏工作表与公式脱敏开关、高密栅格防泄密预览模式（同步在 `/compliance` 文档密级标签表单补齐 `forceRasterPreview` 开关与徽标）、各格式默认视图（表格/幻灯片 vs PDF）以及按扩展名启停的格式白/黑名单安全矩阵。
  - 升级系统诊断中心文档预览标签页（`OfficePreviewDiagnosticsExtras`）：展示按引擎来源（`gotenberg`/`libreoffice_cli`/`builtin`）与状态拆分的缓存产物计数与占用体积、L1 `hotcache`/PDF 线性化器可用状态、缓存表格快照与基础光栅页计数、格式支持矩阵、Gotenberg 子模块健康、本地无头 LibreOffice 与栅格化器探活、结构化失败明细列表、带 `ConfirmDialog` 二次确认的缓存清理/失败重试动作，以及交互式样例转换自检（`.docx`/`.xlsx`/`.pptx` 端到端耗时、页数、引擎与错误码回显）。
- [x] **运行日志与安全诊断工作台（`/diagnostics`）**：
  - 新增平台侧栏 `/diagnostics` 页面（`admin.diagnostics.*` RBAC 路由守卫），内置三页签：SSE 实时脱敏日志流（级别/关键词/分类/Correlation ID 过滤与 TTL 临时日志级别调整）、零 OS Shell 白名单诊断命令终端（Tab 补全、历史回溯、快捷命令与 Sudo Bearer 提权）以及一键复制 Markdown / 下载 JSON 的 AI 诊断包生成器。
- [x] **员工实时在线态、操作记录轨迹、审计 v2 与桌面端发布分发**：
  - `/users` 新增实时在线状态指示点、活跃端徽章、最近登录时间、在线人数实时统计与「仅看在线」筛选；员工详情抽屉新增第 5 页签「操作记录」并支持一键跳转 `/audit-logs` 对应筛选视图。
  - `/audit-logs` 支持 URL 参数直达（`actor`/`category`/`action`/`ip`/`correlationId`），新增分类、客户端 IP 与关联 ID 过滤及人类可读对象/摘要展示。
  - `/sync-clients` 新增「桌面端版本与更新分发」卡片，支持查看当前更新源策略、同步的 GitHub Releases 列表并一键手动触发刷新；同步补齐 `system.diagnostics`、`audit.policy`、`site.branding` 公告与 `sync.clients` 更新源全量 5 语种配置翻译。
  - 修复 `/teams` 折叠组织树子节点展开为根节点并排的缺陷并新增多层级浏览器回归测试；补齐 `/system`、`/teams`、`/acl`、`/users` 权限/状态/确认门禁，并完成 401/404/500/503 错误页 5 语种本地化。
- [x] **退役 OnlyOffice 策略卡片与 1C1G 客户端优先预览治理对齐（`/system`）**：
  - 移除 `OfficeEditorPolicyCard` 与 OnlyOffice 配置单元，在 `OfficePreviewPolicyCard` 中对齐 `client_only` 客户端优先策略默认配置与可选服务端 DLP 栅格治理，并同步更新 OpenAPI 强类型定义与 5 语种翻译。
- [x] **工作区体验策略治理、表单分页治理与 CSV 筛选对齐（`/`、`/system`、`/shares`、`/users`）**：
  - 运行时配置引擎新增 Schema 驱动的 `EnumStringListEditor`（多选筹码与顺序重排），用于配置 `site.portal` 6 项工作区体验策略（`workspaceEnabledSuites`、`workspaceDefaultHomeModules`、`workspaceZeroModalCreation`、`workspaceDefaultDocWidth`、`workspaceSidePeekEnabled`、`workspaceAutoCollapseTreeOnFocusRoutes`）；仪表盘首页新增「工作区体验策略」快捷入口，`/system` 顶部 8 标签栏升级为可横向滚动标签条。
  - `/shares` 支持按权限自动选择默认可见标签页与浏览器 `popstate` 历史同步，并将「表单治理」接入 `GET /api/v1/admin/forms` 服务端筛选与分页；`/users` 员工 CSV 导出补齐 `teamId`、`includeSubteams` 与 `createdAfter` 筛选参数对齐。
