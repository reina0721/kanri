# 后端与全仓工程文档

[← 返回后端首页](../README.md) · [仓库首页](../../README.md)

## 架构（`architecture/`）

| 文档 | 内容 |
|---|---|
| [后端架构总览](architecture/overview.md) | 四象限微内核单向依赖、持久领域事件发件箱、实时网关、异构多存储拓扑、CAS 内容寻址、三平面权限与审计哈希链设计。 |
| [Web 知识工作区文档](../../frontend/docs/README.md) | `web/` 知识工作区视觉微排版、双模无损编辑器、1C1G 纯前端 Office 预览与活体交互细节不变量。 |
| [管理控制台文档](../../console/docs/README.md) | `console/` 高密度企业治理工作台、OpenAPI 派生契约、Step-Up 提权隔离与多存储拓扑编排架构。 |
| [桌面同步客户端说明](../../desktop-win/README.md) | `desktop-win/` Wails v3 托盘端、`kanri-syncd` 服务守护进程、CFAPI 按需水合与动态同步治理。 |
| [命令行工具与生产部署](../../deploy/README.md) | [`kanri-cli`](../../cli/README.md) 自动化客户端、五服务生产镜像、Compose / Helm 编排与一键升级脚本。 |

## 规范（`specs/`）

| 文档 | 内容 |
|---|---|
| [HTTP 协议、鉴权与流式安全](specs/http-and-auth.md) | `/api/v1` 响应信封、会话 Cookie / Step-Up Bearer / `kr_pat_` 令牌、预览与下载 HMAC 隔离闸口及安全响应头契约。 |
| [异构多存储拓扑与持久层契约](specs/storage-topology-and-datastore.md) | `<dataDir>/topology.json` Schema v2、三路数据库驱动、`ds:` 字段与索引契约、`blobGroups`/`datastoreGroups` 及在线跨引擎迁移协议。 |
| [对外契约表面锁](specs/surface-lock.json) | 路由、OpenAPI、配置键、存储描述符与持久化字段兼容性基线（由 `make surface-check` 校验）。 |

## 指南（`guides/`）

| 文档 | 内容 |
|---|---|
| [开发与测试](guides/development-and-testing.md) | 容器热重载联调、引擎无关自治扩展叶开发步骤与后端分层验证门禁排查。 |
| [运行维护与发布](guides/operations-and-release.md) | 五个可交付静态进程分工、1C1G Office 混合策略、存储在线热切与多架构发布审计。 |

## 计划与清单（`plans/` 与 `project_plan/`）

| 文档 | 内容 |
|---|---|
| [飞书 × Notion 云原生办公空间与光学器物实施总契约](../../project_plan/2026-12-25-feishu-notion-office-paradigm/README.md) | 六大云原生办公套件（云文档、独立专业表单、三层表格、白板、双向思维笔记）、`dokidoki` 光学亚克力整建制迁入、多页签分屏壳层与六大关系链门禁总契约（[全部专题索引](../../project_plan/README.md)）。 |
| [阶段能力进阶路线](plans/iteration-roadmap.md) | Wave 0–Wave 4 企业知识库、协同治理与多端交付演进脉络。 |
| [存储可观测性与数据流转专题](plans/storage-observability-and-mobility.md) | 多存储池容量对账、`blobGroups` 与零停机跨引擎数据迁移设计。 |
| [后端功能清单（已实现 / 待建）](plans/backend-features-implemented.md) | `backend/` 已落地能力台账与[后端待建池](plans/backend-features-unimplemented.md)。 |
| [Web 工作区清单（已实现 / 待建）](plans/web-features-implemented.md) | `web/` 已落地能力台账与[Web 待建池](plans/web-features-unimplemented.md)。 |
| [管理控制台清单（已实现 / 待建）](plans/console-features-implemented.md) | `console/` 已落地能力台账与[控制台待建池](plans/console-features-unimplemented.md)。 |
| [Windows 桌面端清单（已实现 / 待建）](plans/desktop-win-features-implemented.md) | `desktop-win/` 已落地能力台账与[桌面端待建池](plans/desktop-win-features-unimplemented.md)。 |
| [跨端已知问题台账](plans/known-issues.md) | 历史跨端缺陷定位、不变量修复与核销记录。 |

## 演进与决策（`changelog/`）

| 文档 | 内容 |
|---|---|
| [ADR：异构多存储拓扑与引擎无关持久层](changelog/adr/2026-12-08-heterogeneous-multi-store-topology.md) | 三库默认物理隔离、十驱动矩阵与运行时句柄热切换决策。 |
| [ADR：企业文档预览、检索、协同、DLP 与动态控制面](changelog/adr/2026-12-08-enterprise-collaboration-search-preview-and-dlp.md) | 全文检索、评论提及、签出锁、Yjs 协同与运行时配置体系。 |
| [ADR：存储可观测性、多池对象协调与统一数据流转](changelog/adr/2026-12-11-storage-observability-and-mobility.md) | `blob_placements` 账本、五层容量扫描与在线迁移协调器。 |
| [ADR：静态加密、全媒介合规、审计哈希链与知识治理](changelog/adr/2026-12-11-encryption-compliance-siem-and-knowledge-governance.md) | AES-256-GCM 信封密钥环、法定保留、审计哈希链、SIEM 与多级审批。 |
| [ADR：跨空间治理、依赖探针、知识库导入、IM 推送与 OCR](changelog/adr/2026-12-11-governance-probes-kb-import-im-ocr-and-sensitivity.md) | 外链审查、连通性探针、异步导入、多通道推送及密级标签。 |
| [ADR：只读 Office 预览管线与安全光栅化](changelog/adr/2026-12-12-office-suite-readonly-preview-architecture.md) | 服务端多引擎转换与高密级防下载 PNG 光栅化水印。 |
| [ADR：Windows 桌面双向同步端与动态同步治理](changelog/adr/2026-12-12-windows-desktop-sync-client-architecture.md) | `kanri-desktop` + `kanri-syncd` 双进程架构与 `sync.clients` 策略上限。 |
| [ADR：身份联邦、通行密钥、内容 DLP/防病毒与权限隔离 RAG](changelog/adr/2026-12-12-enterprise-identity-dlp-rag-delivery-and-desktop-evolution.md) | OIDC/SAML/LDAP/SCIM、Passkeys、ClamAV/ICAP 闸口与 ACL 隔离语义检索。 |
| [ADR：用户生命周期、组织架构配置与统一工作区 RBAC](changelog/adr/2026-12-15-user-lifecycle-org-provisioning-and-workspace-rbac.md) | 员工注册与软/硬删除生命周期、部门编排与统一角色模板。 |
| [ADR：用户反馈分诊、评论 CAS 附件与编辑器拖拽上传](changelog/adr/2026-12-15-user-feedback-and-unified-editor-upload.md) | 站内反馈闭环、评论内容寻址附件与编辑器内联占位上传。 |
| [ADR：批量员工治理、离职资产交接与安全加固](changelog/adr/2026-12-16-user-governance-bulk-lifecycle-handover-and-hardening.md) | CSV 导入、五步离职交接与纪念化保护。 |
| [ADR：组织层级汇报线与统一 RBAC 授权](changelog/adr/2026-12-16-org-hierarchy-rbac-unified-authorization.md) | 部门层级树、上级汇报线与角色继承计算。 |
| [ADR：空间托管责任、可见性解耦与孤儿空间治理](changelog/adr/2026-12-16-space-stewardship-visibility-decoupling-and-orphan-governance.md) | 空间负责人交接、可见性策略与无主孤儿空间巡检认领。 |
| [ADR：三平面统一授权模型（Teams × RBAC × ACL）](changelog/adr/2026-12-16-three-plane-authorization-teams-rbac-acl.md) | 组织 SCP 权限上限、RBAC 角色与节点 12 项细粒度 ACL 合流求值。 |
| [ADR：数据流转可靠性、身份存储安全加固与契约保真](changelog/adr/2026-12-21-mobility-reliability-security-and-contract-hardening.md) | 迁移切流写围栏加固与 OpenAPI 响应结构保真度收紧。 |
| [ADR：PostgreSQL 性能恢复、零碰撞迁移、存储池组与 3-2-1 备份](changelog/adr/2026-12-21-pg-perf-mobility-datastore-groups-and-backups.md) | 批量建表建索引、`datastoreGroups` 读写路由与加密备份校验。 |
| [ADR：客户端优先高保真 Office 预览与可插拔在线编辑器](changelog/adr/2026-12-22-office-client-preview-and-pluggable-editor.md) | 已被 2026-12-24 ADR 取代的历史方案记录。 |
| [ADR：1C1G 单核浏览器 Office 预览与原生云文档协同收敛](changelog/adr/2026-12-24-feishu-native-preview-and-cloud-docs.md) | 移除外置 OnlyOffice 在线编辑，收敛至 `@silurus/ooxml` 单核沉浸预览与原生云文档/多维表协同。 |
| [升级指南：移除外置 Office 在线编辑](changelog/upgrades/v0-2-0-retire-external-office-editor.md) | 下线 `officeedit` / `onlyoffice` 路由与配置键的迁移与回切兼容说明。 |
| [升级指南：邮箱双因素认证登记](changelog/upgrades/v1-email-factor-enrollment.md) | 邮箱双因素因子迁移与回切兼容说明。 |
| [升级指南：外链分享流权限与令牌](changelog/upgrades/v1-share-streams.md) | 分享流式票据升级与回切兼容说明。 |
