# Kanri 后端功能清单（已实现）

> 架构基线：纯 Go 1.27 (`CGO_ENABLED=0`) 四象限零跨叶耦合内核 + 异构多存储拓扑（默认 3 个纯 Go SQLite 物理隔离 `config.db` / `data.db` / `audit.db`，可混搭 SQLite / PostgreSQL / MongoDB、Memory / Redis、Local / S3 / R2 / MinIO、Memory / Redis / NATS）+ 5 语种（`en`, `zh-Hans`, `zh-Hant`, `ja`, `ko`）全量校验 + OpenAPI 3.1（435 个接口，29 个存储域描述符，43 个配置单元）。

---

## 1. 身份认证、账号与会话安全 (`domains/identity/*`)

- [x] **首启初始化引导与状态探测 (`GET /api/v1/auth/bootstrap/status`, `POST /api/v1/auth/bootstrap`)**：公开返回布尔初始化状态供控制台自动路由；空库状态下一次性创建首位 `super_admin` 账号并下发登录会话，二次调用永久返回 `409 Conflict`。
- [x] **员工账号后台创建、批量运维与 CSV 导出 (`POST /api/v1/admin/users`, `/bulk-restriction`, `/bulk-unlock`, `/export`, `POST /api/v1/admin/rbac/users/bulk-roles`)**：管理员支持创建账号、重置密码（联动会话吊销策略 `security.login.adminPasswordResetRevokeSessions`）、查看活跃会话与一键踢出、手动解锁、批量封禁/解封/禁言/解锁、批量分配角色（受 `security.login.adminBatchOpMaxUsers` 约束并保护操作者与最后一名超管）及 Bearer-only UTF-8 CSV 导出（带 `X-Export-SHA256` 摘要）；自助注册策略支持 `closed` 关闭模式，找回密码受 `security.login.allowSelfPasswordReset` 动态控制。
- [x] **账号登录/登出/会话管理与动态登录安全策略 (`security.login`)**：Argon2id 密码哈希、单 Cookie (`kanri_session`, `HttpOnly`, `Secure`, `SameSite=Lax`)、写请求 CSRF Origin 校验、可热配置密码复杂度/失败锁定阈值/会话有效期、多设备会话管理与账号清理生命周期。
- [x] **二次验证与邀请体系 (`verification`, `invitations`, `identity.invitations`)**：TOTP（带时间步 `LastUsedStep` 重放防护）/ 邮箱验证码 / 受 `security.login.allowMagicLinkLogin` 与 `site.branding.publicBaseUrl` 控制的 Magic Link / 敏感操作二次验证 (`step-up`) 流程；支持邀请码分页检索、状态筛选、带备注批量生成（上限受 `identity.invitations.adminBatchMaxCount` 动态控制）、全生命周期详情检视与作废。
  - 邮箱两步验证经密码复核、投递和一次性验证码确认生效；超级管理员可以审计重置员工因子。强制验证的账号通过限用途凭证重新登记。 [验证接口](../../extensions/domains/identity/verification/openapi.yaml)
- [x] **细粒度作用域个人访问令牌 (`pats`)**：签发 `kr_pat_` 前缀 PAT，支持 10 项最小权限作用域与运行时作用域白名单交集校验，提供管理员按员工列举、单条及全量吊销接口 (`/api/v1/admin/users/{accountId}/tokens*`)，强制联动账号封禁/禁言状态，PAT 永不继承平台超管 ACL 豁免权。
- [x] **控制台角色与路径权限 (`rbac`)**：内置受保护 `super_admin` (`*`) 通配角色与全量后台 `admin.*` 权限种子（含 `admin.jobs.*`、`admin.cluster.read`、`admin.maintenance.*`、`admin.secrets.write`、`admin.audit.write`、`admin.retention.read`、`admin.retention.write`），支持角色元信息修改 (`PATCH /api/v1/admin/rbac/roles/{roleId}`)、当前主体生效权限查询 (`GET /api/v1/me/permissions`)、`rbac.permissions@1` 被动注册与跨实例 `realtime.broker@1` 缓存失效广播。内置权限和超级管理员角色的说明支持五种语言，按当前语言搜索后再分页；自定义角色和权限沿用管理员填写的说明。
- [x] **组织级活跃度、安全态势与全组织会话治理 (`accounts`, `profiles`, `site/cluster`)**：通过无热路径额外 RTT 的 30 秒合并刷新持久化 `user_daily_activity` 与 `security_daily_metrics`，提供 DAU/MAU 趋势（`GET /api/v1/admin/analytics/activity`）、全员与管理员 MFA 覆盖率及登录失败/锁定趋势（`GET /api/v1/admin/security/posture`）、全组织活跃会话分页检索与 Bearer-only 单条/批量强制下线（`GET /api/v1/admin/sessions`、`DELETE /api/v1/admin/sessions/{sessionId}`、`POST /api/v1/admin/sessions/revoke-bulk`，强制保护操作者自身会话）；员工管理列表补充 `authenticatorType`/`mfaEnabled` 状态与 `mfa_enabled`/`mfa_disabled` 筛选；首页仪表盘聚合 `publicSharesCount`、`mfaCoveragePercent`、`activeSessionsCount` 与 `lockedAccountsCount`。
- [x] **员工目录、头像与偏好设置 (`profiles`)**：企业员工名片、模糊搜索员工目录 (`GET /api/v1/users/directory`)、批量账号反查名片 (`POST /api/v1/users/resolve`)、用户名保留与批量反查 (`profiles.username-lookup@1`)、个人头像上传与静态读取 (`POST /api/v1/me/avatar`, `GET /api/v1/avatars/{accountId}/{file}`)、界面语言/主题与编辑器偏好持久化。

## 2. 组织架构与多级团队 (`domains/org/teams`)

- [x] **多级部门/项目组树 (`POST/GET/PATCH/DELETE /api/v1/admin/teams`, `/api/v1/teams`)**：支持任意深度上下级部门与跨部门项目组、Slug 与父级更新，内置成环检测与 `ancestorTeamIds` 级联维护。
- [x] **成员管理与团队管理员自管理 (`/api/v1/teams/{teamId}/members`, `/admin/teams/{teamId}/members/batch`, `/admin/users/{accountId}/teams`)**：批量增删成员、设定 `member` / `manager` / `owner` 角色，支持按员工查询与一键移出所有团队供离职回收编排。
- [x] **递归归属缓存与全局纪元 (`teams.membership@1`)**：一次解析用户直属及所有上级部门 ID 集合，并支持批量团队摘要查询供分部门容量统计汇总；任何成员变动自动递增 `MembershipEpoch`，触发 ACL 与桌面端缓存失效。
- [x] **员工离职/注销联动清理 (`accounts.cleanup@1`)**：账号清理时自动移出所有团队并刷新成员纪元。

## 3. 内容寻址存储、配额硬限制与隔离流媒体闸口 (`domains/storage/blobs`)

- [x] **SHA-256 内容寻址存储 (CAS)**：对象键 `blobs/<h[:2]>/<h[2:4]>/<h>`，跨空间、跨版本、跨桌面同步天然去重秒传。
- [x] **批量去重预检 (`POST /api/v1/storage/blobs/check`) 与单文件/分片直传及断点续传 (`/api/v1/storage/uploads*`)**：强制校验真实字节 SHA-256 与动态 `storage.quotas` 全局单文件上限，支持上传会话状态查询 (`GET /api/v1/storage/uploads/{uploadId}`) 与分片完成确认 (`POST /api/v1/storage/uploads/{uploadId}/parts/{partNumber}/ack`)。
- [x] **物理隔离的在线预览闸口 (`GET /api/v1/storage/preview/{token}`) 与下载闸口 (`GET /api/v1/storage/download/{token}`)**:
  - 预览 Token 与下载 Token 携带独立 HMAC-SHA256 `action` 声明，跨路由重放直接返回 `403 Forbidden`。
  - 预览流与受控下载流集成 `docpreview.converter@1`：支持纯 Go PNG/JPEG/WebP 与 PDF 平铺斜纹 CJK 动态水印（强制水印失败时严格 fail-closed，缺失 CJK 字体返回 `ErrCJKFontUnavailable`）；空间启用 `watermarkOnDownload` 时对 PDF/图片受控下载流动态烧录水印（`X-Kanri-Watermarked: true`）；Markdown/纯文本保留浏览器原生内联流并附带 `Cache-Control: private, no-store`。
  - 下载流携带 CIDR 绑定校验并在流式输出前二次复核 `dlp.evaluator@1.CheckDownloadIP`，输出 `Content-Disposition: attachment` + 强 `ETag` + `Range` 断点续传；向 `spaces` 提供 `OpenBlob` 流式读取端口支撑零内存缓冲的权限感知 ZIP 打包归档。
- [x] **存储配额硬限制与分部门容量统计 (`/api/v1/spaces/{spaceId}/usage`, `/api/v1/admin/storage/usage*`)**：在 `storage/blobs`、`library/spaces` 与 `org/teams` 维度分别统计逻辑容量、回收站容量、历史版本容量与去重后物理 CAS 占用；写入前强制执行空间/全局配额硬限制与预警阈值，配合定时校准任务 (`spaces.usage-reconcile`) 保障账目准确。
- [x] **两阶段孤儿对象垃圾回收与监控 (`blobs.gc-sweep`, `GET /api/v1/admin/storage/gc-stats`)**：通过 `blobs.uses@1` 汇聚空间活跃节点、历史版本、审批待发布草稿与预览转换缓存引用，按可配置冷静期 (`storage.quotas.gcGraceHours`) 与动态扫描周期 (`gcSweepIntervalHours` / `trashPurgeIntervalHours` / `usageReconcileIntervalHours`) 安全回收孤儿对象并记录回收字节数。

## 4. 细粒度 ACL 权限引擎与端到端 DLP 防泄漏 (`domains/access/acl`, `domains/access/dlp`)

- [x] **12 项原子能力与 7 套内置/自定义权限模板 (`/api/v1/acl/presets`)**：支持 `user` / `team` / `all_users` 三维授权与显式拒绝优先、阻断继承 (`inheritParent: false`)、祖先隐式穿越 (`traverseOnly`)、权限解释诊断 (`/acl/effective`)、跨空间权限审计与一键离职清权。
- [x] **目录级策略开关 (`GET/PUT /api/v1/spaces/{spaceId}/nodes/{nodeId}/acl/policy`)**：按目录或单文件独立配置继承策略、审批闸口 (`approvalRequired`)、敏感下载二次验证 (`requireStepUp2FA`) 与节点级允许下载 IP 段 (`allowedCidrs`)。
- [x] **端到端 DLP 防泄漏、文档密级标签与合规复审报告导出 (`domains/access/dlp`, `domains/access/acl`, `domains/access/retention`, `security.dlp`)**：
  - 全局与节点级下载/同步 IP 白名单、黑名单（拒绝优先于白名单与可信内网）校验（`CheckDownloadIP` / `CheckSyncIP`），并提供跨空间受保护目录清单（`GET /api/v1/admin/dlp/protected-nodes`）与实时 IP 策略测试器（`POST /api/v1/admin/dlp/ip-test`）。
  - 组织级文档密级标签字典（`/api/v1/admin/dlp/sensitivity-labels*`、`GET /api/v1/security/dlp/sensitivity-labels`、`dlp.sensitivity@1`），支持绑定空间默认密级与节点密级并在分享、预览、下载与 ZIP 归档路径自动联动强制水印、禁止公开/全部外链、强制下载二次验证与禁止下载。
  - 通过被动槽位 `compliance.report-contributors@1` 聚合安全态势、DLP 与密级、Legal Hold/WORM 留存、权限复审与外链/待复审文档，提供 `GET /api/v1/admin/compliance/posture` 与 Bearer-only 合规复审报告导出（`POST /api/v1/admin/compliance/reports/export`，支持 JSON/CSV 与 `X-Export-SHA256` 校验摘要）。
  - 敏感目录下载与 ACL 变更二次验证 (`GET /api/v1/security/dlp/status`, `POST /api/v1/security/step-up/email-code`, `POST /api/v1/security/step-up/verify`)，支持 TOTP 与邮箱验证码并颁发短时 Step-up 凭证；空间动态水印模板插值驱动服务端 PDF/图片水印与在线预览遮罩。
- [x] **法定保留与文档 WORM 留存策略 (`domains/access/retention`, `retention.guard@1`, `security.retention`)**：独立管理 Legal Hold 案件（`/api/v1/admin/retention/legal-holds*`）与治理/不可逆合规两态 WORM 策略（`/api/v1/admin/retention/worm-policies*`），向 Web 提供空间保护状态查询（`GET /api/v1/spaces/{spaceId}/retention/status`）。在 `spaces` 删除/移动/编辑/回收站清空/定时清理路径拦截受保护对象，并经 `blobs.uses@1` 独立钉住受保护 Blob（`retention_pinned_blobs`）防止 GC 误删。

## 5. 资料空间、版本秩序、审批流与在线预览 (`domains/library/*`, `domains/preview/renderer`)

- [x] **资料空间、稳定 ID 目录树、乐观锁、个人视图与跨空间外链治理 (`domains/library/spaces`)**：支持跨平台命名安全、空间列表远程搜索分页、取消归档 (`POST /api/v1/spaces/{spaceId}/unarchive`)、跨空间最近动态 (`GET /api/v1/me/activity`)、最近打开/编辑记录 (`GET/POST /api/v1/me/recent`)、我的分享与共享给我 (`GET /api/v1/me/shares`, `GET /api/v1/me/shared-with-me`)、ACL 过滤标签汇总 (`GET /api/v1/tags`, `GET /api/v1/spaces/{spaceId}/tags`)、行级文本 Diff、无损版本恢复、回收站删除人追踪与定时清理、受控文件/文件夹分享及跨空间管理员外链审计与批量/单条紧急撤销 (`GET /api/v1/admin/shares`, `DELETE /api/v1/admin/shares/{shareId}`, `POST /api/v1/admin/shares/revoke-bulk`)。
- [x] **外部知识库异步导入管线 (`domains/library/spaces`, `cmd/async-worker`)**：通过 `jobs.QueueHeavy` (`spaces.kb-import`) 支持异步导入 Markdown ZIP、Confluence Space Export（`entities.xml`/HTML + 附件，经 `html-to-markdown/v2` 与 `x/net/html` 转换）与 Notion Export（自动解包嵌套 ZIP、清理 32 位 UUID 后缀与 CSV 表格），内置防 Zip-Slip 与体积/文件数/深度动态上限（`library.spaces.import*`），自动保留目录层级、将内嵌图片与附件上传至 CAS 并重写为 `kanri-node://` 引用，同时修正页面互链、更新反向链接与全文索引并产出结构化导入报告（`POST/GET /api/v1/spaces/{spaceId}/imports*`）。
- [x] **批量节点操作与权限感知流式 ZIP 归档 (`domains/library/spaces`, `library.spaces`)**：支持多节点原子批量移动/复制/删除/打标与回收站批量还原/清空（共享单次空间修订号，原子校验逐项 ACL、`locks.checker@1` 排他锁、`retention.guard@1` 合规策略与审批闸口）；提供多节点/整目录流式 ZIP 打包下载会话（`POST /api/v1/spaces/{spaceId}/archives/zip`、`GET .../archives/zip/{token}`）与分享文件夹 ZIP 打包下载（`GET /api/v1/shares/{token}/archive.zip`），流式写入不缓冲整包进内存，实时逐文件校验 `download` 能力、DLP IP/Step-Up、防 Zip-Slip 与单包上限并过滤无权节点。
- [x] **双向链接图谱、文档模板、空间蓝图、结构化元数据与容量/热点分析 (`domains/library/spaces`)**：
  - 维护 `kb_node_links` 解析 `[[Page]]` 与 `kanri-node://` 互链，提供跨空间链接补全（`GET /api/v1/links/suggest`）、出链与 ACL 过滤反向链接查询（`GET .../links`、`/backlinks`），并在节点重命名/移动后自动保链。
  - 支持空间级与全局文档模板（`kb_doc_templates`，支持 `{{title}}`/`{{date}}`/`{{author}}`/`{{space}}` 变量插值创建文档）与空间蓝图（`kb_space_blueprints`，一键生成初始目录树、种子文档、默认水印/回收站/属性模式与 ACL 预设）。
  - 支持空间结构化属性模式（`kb_space_property_schemas`）、文档生命周期状态（`draft`/`in_review`/`published`/`archived`）、负责人、生效日期、复审周期、标记已复审（`POST .../review`）、待复审列表（`GET /api/v1/me/reviews-due`）与定时复审提醒（`spaces.review-reminders`），并向全文检索暴露元数据分面筛选。
  - 定时采集每日存储容量快照（`storage_capacity_snapshots`，`spaces.capacity-snapshot`）与节点访问热点（`kb_daily_node_metrics`），提供 `GET /api/v1/admin/storage/usage/history` 与 `GET /api/v1/admin/analytics/spaces/top`。
- [x] **多级串行审批链、委派转交、超时升级与跨空间监管 (`domains/library/approvals`, `library.approvals`)**：针对启用 `approvalRequired` 的目录拦截直接写入，支持单级/多级串行审批链（每级独立配置审批人、会签人数 `quorumCount` 与 SLA 小时数）、个人审批队列（`GET /api/v1/me/approvals`）、跨空间管理员待审监管队列与超时升级统计（`GET /api/v1/admin/approvals`, `GET /api/v1/admin/approvals/summary`, `GET /api/v1/admin/approvals/{requestId}/diff`）、审批前文本 Diff 对比、防自审校验、审批人委派转交（用户委派受 `allowStageDelegation` 约束，管理员支持 `POST /api/v1/admin/approvals/{requestId}/delegate` 介入）、带动态冷却间隔（`remindCooldownMinutes`）的催办提醒（`POST .../remind`）、后台定时超时自动升级（`approvals.escalation-sweep`），以及经 `spaces.version-writer@1` 原子发布入最新版。
- [x] **服务端文档预览转换器、Gotenberg 探活与可选文档 OCR 抽取管线 (`integrations/docconverter` + `domains/preview/renderer`, `preview.renderer`, `preview.ocr`)**：
  - 纯 Go (`CGO_ENABLED=0`) 内置引擎基于 `pdfcpu`、`excelize`、`dslipak/pdf`、`fpdf` 与 `imaging` 实现 Office/PDF 文本抽取、PDF 转换、单页切片、动态斜纹水印烧录（含单页预览平铺支持）与有界 PNG 缩略图生成，并支持按需热配置外部高保真转换服务（受 SSRF 安全出网策略管控）与管理台连通性探活（`GET /api/v1/admin/preview/status`, `POST /api/v1/admin/preview/probe`, `POST /api/v1/admin/preview/watermark-sample`）。
  - 提供被动 OCR 集成槽（`docconverter.ocr-provider@1`）与零依赖默认（`preview.ocr.driver = "disabled"`），内置外部 HTTP OCR 服务（经 `outboundhttp.safe-client@1`）与本地 `tesseract_cli` 驱动；支持图片直接识别与扫描件 PDF 抽页图回退识别（经 `pdfcpu`），按 `sourceSha256` 持久化缓存识别结果、发出 `preview.ocr_completed` 领域事件自动纳入全文检索，并提供 `POST /api/v1/admin/preview/ocr/probe` 探活接口。

## 6. 全文检索与内容索引引擎 (`integrations/searchindex` + `domains/search/engine`)

- [x] **多驱动热切换全文检索 (`search.engine`)**：基于中立契约 `searchindex.client@1`，默认内置纯 Go Bleve v2（启用 CJK 分词与高亮片段），并支持在管理控制台热切换至外部 Meilisearch 或 OpenSearch 集群（经 SSRF 安全出网传输）。
- [x] **领域事件增量同步、驱动切换前探活与全量重建 (`/api/v1/admin/search/status`, `POST /api/v1/admin/search/probe`, `POST /api/v1/admin/search/reindex`)**：监听节点变更及 `preview.ocr_completed` 事件异步抽取正文（含扫描件 PDF 与图片 OCR 文本）并更新索引；支持切换 Meilisearch / OpenSearch 前经 `outboundhttp.safe-client@1` 执行连通性与鉴权探活（空索引健康识别且跨端点切换不泄漏旧密钥），管理员可按空间或全库触发后台重建。
- [x] **强制实时 ACL 批量过滤**：`GET /api/v1/search` 返回的所有全文命中均实时经 `acl.evaluator@1.EvaluateBatch` 复核 `browse` 权限（无权文档零泄漏），对无 `preview` 权限的条目自动剥离正文高亮片段。

## 7. 文档签出锁、实时协同、评论与多通道通知 (`domains/library/locks`, `domains/collab/*`, `integrations/pushdelivery`)

- [x] **文档签出锁、跨空间强解与 Yjs CRDT 实时多人协同 (`domains/library/locks`, `library.collab`)**：
  - 支持排他锁 (`exclusive`) 与提醒锁 (`advisory`) 的签出、续期、释放、管理员跨空间活跃锁检索与带理由强制解锁 (`/api/v1/spaces/{spaceId}/nodes/{nodeId}/lock`, `GET /api/v1/admin/locks`, `DELETE /api/v1/admin/locks/{spaceId}/{nodeId}`)；零成环读取单元 `locks.checker@1` 在 `spaces` 写路径与桌面同步推入前自动拦截排他锁冲突。
  - 提供一次性票据鉴权的 WebSocket Yjs sync-protocol v1 二进制协同房间 (`/collab/session`, `/collab/ws`)，支持服务端首次接入原子播种初始 Yjs V1 状态（防并发首次进入文本重复）与 `{"type":"synced"}` 握手帧、持久化更新日志压缩重放、跨实例 `realtime.broker@1` 广播、优雅排空 (`realtime.drain@1`) 以及将协同快照归档为正式版本 (`/collab/archive` → `spaces.version-writer@1`)。
- [x] **文档评论、版本批注与 ACL 校验 `@提及` (`domains/collab/comments`, `collab.comments`)**：支持文件与指定版本锚定、选区锚点、嵌套回复、解决/重新打开状态流转；解析 `@username` 并强制逐个通过 `acl.evaluator@1` (`browse`) 校验，确保无权用户绝不收到提及通知或文档标题泄漏。
- [x] **多通道通知中心、五语品牌模板、原生移动推送与企业 IM 集成 (`domains/collab/notifications` + `integrations/pushdelivery`, `notifications`, `push.delivery`)**：
  - 站内信收件箱与已读实时同步 (`/api/v1/me/notifications*`)、个人渠道偏好/免打扰时段/定时摘要 (`/notification-preferences`, `notifications.digest-sweep`) 与保留清理任务 (`notifications.cleanup-sweep`)；通过 `platform.realtimehub.publisher` 确保 `async-worker` 派发的通知同步广播至实时网关。
  - 五语种（`en`/`zh-Hans`/`zh-Hant`/`ja`/`ko`）品牌化 HTML/纯文本邮件通知模板（附带文档/评论/审批深链）；异步推送作业基于 `JobContext.Checkpoint` 实现单设备去重重试与失效订阅清理，支持 Web Push (VAPID via `webpush-go`)、原生 FCM HTTP v1（`golang-jwt/jwt/v5` + SSRF 安全出网）、原生 APNs HTTP/2（`sideshow/apns2` + SSRF 安全出网）与通用移动推送网关。
  - 提供管理台 VAPID 密钥对一键生成 (`POST /api/v1/admin/notifications/vapid/generate`)、通知诊断状态与测试推送 (`GET /api/v1/admin/notifications/status`, `POST /api/v1/admin/notifications/push/test`, `POST /api/v1/me/push-devices/{deviceId}/test`)，以及支持飞书、钉钉、企业微信、Slack 与 Microsoft Teams 的企业 IM 机器人通道管理与加密凭据轮换 (`/api/v1/admin/notifications/im-channels*`)。

## 8. 事件 Webhook 与跨平台/移动端同步 (`domains/integrations/webhooks`, `domains/sync/desktop`)

- [x] **事件 Webhook 与开放集成 (`domains/integrations/webhooks`, `integrations.webhooks`)**：支持空间级与全局级订阅管理（含按 `scope=global|space|all` 与 `spaceId` 聚合检索）、通配符事件过滤（`node.*`, `space.*`, `approval.*`, `comment.*`, `share.*` 等）、全局与空间双端一致的密钥轮换 (`POST .../rotate-secret`)、连通性测试、按状态/事件筛选的投递日志与载荷查询 (`payloadJson`) 及失败重投 (`POST .../deliveries/{deliveryId}/redeliver`)；使用 `standard-webhooks` 规范签名（`webhook-id`, `webhook-timestamp`, `webhook-signature` + `X-Kanri-Signature-256`），强制经 `outboundhttp.safe-client@1` 防 SSRF 投递并支持失败重试与连续失败自动停用。
- [x] **跨平台桌面同步与移动端离线加密缓存 (`domains/sync/desktop`, `sync.clients`)**：
  - 支持 Windows / macOS / Linux / iOS / Android 客户端设备类型、系统版本、架构与文件系统能力登记、Unicode NFD→NFC 规范化、可配置忽略文件规则（`.DS_Store`, `Thumbs.db`, `._*` 等）、按目录子树的增量/选择性清单拉取 (`?rootNodeId=` / `?prefix=`)、移动操作完整逆向回滚 (`RollbackSyncRevision`) 以及 DLP 同步 IP 策略校验。
  - 新增移动端离线加密缓存租约 (`/api/v1/sync/offline-sessions*`) 与管理员远程擦除指令 (`POST /api/v1/admin/sync/clients/{clientId}/remote-wipe`)；客户端心跳自动核验 `aclEpoch` 与远程擦除标记并返回 `wipeRequired: true`。

## 9. 站点运行时配置、异构多存储拓扑与工程门禁

- [x] **站点运行时配置、合规审计导出与后台任务/集群/维护控制面 (`domains/site/*`)**：
  - 公开站点配置投影接口 (`GET /api/v1/site/config`) 按白名单下发顶层品牌与公告字段、`portal`、`auth`（含动态 `registrationMode` 与 `allowPasswordReset`）、`storage`、`pats`、`preview`（含 `pollTimeoutSeconds`/`zipPreviewMaxMb`/`csvPreviewMaxRows`）、`realtime` 与 `features`（含 `importEnabled`/`sensitivityLabelsEnabled`/`webPushConfigured`/`mobileOfflineCacheEnabled`）；特性开关支持 `allowUids`/`denyUids`/`allowRoles`/`denyRoles` 并在 HTTP 求值链路实时解析 `rbac.user-roles@1` 角色列表。
  - 合规审计支持按命名对象引用（`space:`/`team:`/`node:`/`sync_client:` 等）检索与 `csv`/`json`/`ndjson` 带 SHA-256 摘要流式导出。
  - 新增集群心跳与探针延迟看板 (`domains/site/cluster`：`/api/v1/admin/cluster/nodes`, `/health`)、定时任务检视与手动触发 (`domains/site/jobsadmin`：`/api/v1/admin/jobs*`)、密钥托管元数据与本地签名状态概览 (`GET /api/v1/admin/secrets`)，以及统一持久化 CLI/Console 报告的数据维护 HTTP 控制面 (`system/maintenance` + `domains/site/maintenanceadmin`：`/api/v1/admin/maintenance/*`)。
- [x] **统一领域事件总线 (`platform/domainevents`)、统一实时网关 (`domains/realtime/gateway`) 与 SSRF 安全出网 (`system/outboundhttp`)**：支持多副本分布式 WS 票据、`fail-closed` 频道鉴权插槽 (`realtime.channel-authorizers@1`)、主服务同端口挂载 `GET /api/v1/realtime/ws` 与 `GET /api/v1/realtime/sse` 并接入优雅停机排空（`Quiesce`），以及带显式内网白名单策略的安全 HTTP 传输 (`DoWithPolicy`)。
- [x] **事务性领域事件发件箱、后台任务取消/重试与 OTel 可观测 (`platform/domainevents`, `system/jobs`, `domains/site/jobsadmin`, `system/observability`, `system/http`)**：持久化发件箱表（`domain_outbox_events`，指数退避重试与死信队列，支持 `system.outbox` 动态配置）；后台任务检查点续传、运行中任务取消（`POST /api/v1/admin/jobs/{jobId}/cancel`）与死信/失败重试（`POST /api/v1/admin/jobs/{jobId}/retry`）；OpenTelemetry OTLP 链路追踪与指标导出，以及支持内网 CIDR 白名单/Bearer 鉴权的 `/metrics` 暴露（`system.observability`）。
- [x] **核心引擎不变量与性能优化 (`domains/library/locks`, `domains/library/approvals`, `integrations/docconverter`, `domains/preview/renderer`, `domains/search/engine`, `domains/library/spaces`)**：Yjs 实时协同 CRDT 压缩（`reearth/ygo`）、分布式票据缓存、Origin 严格校验、定时自动归档与目录审批拦截；审批流指定审批人校验、原子 `pending -> publishing -> approved` 发布状态机与多人会签（`quorumCount`）；纯 Go CJK TrueType 预览与动态 PDF 水印（强制水印 fail-closed）及 `preview_artifacts` TTL/LRU 自动淘汰；`gse` 中文分词、搜索正文高亮片段与多维筛选（`mime`/`kind`/`updatedBy`/`updatedAfter`/`updatedBefore`/`sizeMin`/`sizeMax`）、批量回表消除 N+1 与目录索引；桌面同步清单下推 `cursor`/子树条件与批量变更查询。
- [x] **异构多存储拓扑、单节点遥测、多池协作与统一数据流转 (`system/storage`, `domains/storage/blobs`, `domains/site/storageadmin`)**：
  - 对象位置账本（`blob_placements`、`store_inventory_snapshots`、`blob_mobility_leases`）、`domains.profiles` `KindBlob` 声明、0-RTT 令牌 `storeId` 提示（`api.HintedGrants`）、离线 5 层成分盘点作业（`blobs.inventory-scan`）及租约感知 GC/孤儿清理。
  - 解耦健康态与生命周期态（`idle`/`active`/`replica`/`syncing`/`migrating`/`draining`）、锁无关 `blobHandle` 多池协作组（`blobGroups`：`single_active`、`active_standby`、`read_fallback`）、缓存双读排空宽限与 `KindPubSub` 双桥去重零重启热切换；多节点拓扑镜像同步（`system_topology_snapshots` + `storage:topology-changed`）。
  - 统一数据流转引擎（`storage_mobility_jobs`，令牌桶限速 + 源库 RTT 自适应避让 + 断点续传）：覆盖 Blob 增量克隆/在线迁移/副本同步/静默坏块自愈/冷热分层、Datastore 快照克隆（支持 PII 脱敏与 `TxPartners` 护栏）/在线迁移以及 Cache/PubSub 平滑切换；动态策略由 `storage.telemetry` 与 `storage.mobility` 控制台热配。
- [x] **跨库一致性协调备份与恢复校验 (`system/maintenance`, `domains/site/maintenanceadmin`, `system.backup`)**：协调 `config`/`data`/`audit`/`jobs` 快照（原生 `SnapshotCopier` 或 gzipped NDJSON）与可选 Blob 清单，提供 `POST /api/v1/admin/maintenance/backup`、`GET /backups`、`POST /restore/verify` SHA-256 完整性核验与保留份数自动修剪。
- [x] **防篡改审计哈希链与实时 SIEM 转发 (`system/auditstore`, `domains/site/auditquery`, `audit.siem`)**：每条审计事实顺序串接 SHA-256 链式摘要（`chainSeq`/`prevHash`/`entryHash`）并持久化非 TTL 检查点锚（`audit-chain-heads`、`audit-chain-checkpoints`），提供 `POST /api/v1/admin/audit-logs/verify` 完整性核验与篡改/断号定位；支持 Syslog RFC 5424、CEF、SSRF 安全 HMAC Webhook 与 Gzip NDJSON S3 归档四类 SIEM 订阅目标（`/api/v1/admin/audit-siem/sinks*`）、连通性测试、游标追踪与死信队列重试（`/api/v1/admin/audit-siem/dlq*`）。
- [x] **静态加密、多云 KMS 密钥驱动与信封密钥轮换 (`contracts/infra/secrets`, `system/config`, `integrations/secretreader`, `integrations/objectstorage`, `domains/site/secrets`)**：支持 AWS Secrets Manager、HashiCorp Vault (KV v1/v2)、Azure Key Vault、GCP Secret Manager 与 Kubernetes Secrets 读取驱动；支持 S3/R2 服务端加密（SSE-S3 / SSE-KMS）与本地对象存储 64 KiB 分块 AES-256-GCM 静态加密（保持 O(1) Range 随机读）；为数据库敏感配置、Webhook 签名密钥与 SIEM 凭据提供版本化 `enc:v1:` AES-256-GCM 信封加密，并在 `GET /api/v1/admin/secrets` 与 `POST /api/v1/admin/secrets/rotate-envelopes` 展示密钥环状态与一键信封轮换。
- [x] **全量工程门禁**：10 个中立存储驱动、29 个领域存储描述符、6 套静态编译 Profile、域物理可移除性验证、`tests/arch` 架构守卫、`tools/surfacecheck` Schema v2 与纯 permissive SPDX 许可证检查。
