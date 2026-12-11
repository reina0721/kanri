# Kanri 后端功能清单（未实现 / 后续演进规划）

> 说明：已交付的能力与详细端点已迁移至 [backend-features-implemented.md](backend-features-implemented.md)；跨端演进波次与依赖关系见 [iteration-roadmap.md](iteration-roadmap.md)；已确认的存量缺陷与不变量修复追踪于 [known-issues.md](known-issues.md)。

---

## P0 — 协作、批量操作与治理契约补齐

- [ ] **跨空间企业治理聚合接口 (`domains/library/spaces`, `domains/library/approvals`, `domains/library/locks`, `domains/integrations/webhooks`)**
  - 新增 `GET /api/v1/admin/shares` 与 `DELETE /api/v1/admin/shares/{shareId}`，支持按空间、创建人、访问范围（公开/内部）与状态检索及一键撤销外链。
  - 新增 `GET /api/v1/admin/approvals` 跨空间待审监管队列与超时升级统计；新增 `GET /api/v1/admin/locks` 全局活跃锁查询与管理员跨空间强制解锁。
  - 为 `/api/v1/admin/webhooks` 补齐 `rotate-secret` 与 `deliveries/{deliveryId}/redeliver` 接口，与空间级 Webhook 能力对齐。
- [ ] **外部依赖连通性探针与测试接口 (`domains/search/engine`, `domains/preview/renderer`, `domains/collab/notifications`)**
  - 新增搜索驱动切换前连通性探活（Meilisearch / OpenSearch）、外部文档转换服务（Gotenberg）探活接口，以及管理台 VAPID 密钥对生成与测试推送接口。
- [x] **批量节点操作与权限感知流式 ZIP 打包下载 (`domains/library/spaces`, `domains/storage/blobs`)**
  - 新增空间内多节点批量移动、批量复制、批量删除、批量回收站还原与批量标签编辑接口（共享单次空间修订号，原子校验逐项 ACL、排他锁与审批闸口）。
  - 新增多文件与整目录流式 ZIP 打包下载会话，实时逐文件校验 `download` 能力与 DLP IP/Step-Up 策略，过滤无权或仅预览节点并流式归档，不将整包缓冲进内存。
- [x] **审批流进阶扩展 (`domains/library/approvals`)**
  - 在已交付的指定审批人校验、原子发布与多人会签（`quorumCount`）基础上，继续扩展多级串行审批链、审批人委派转交与超时升级提醒。

## P1 — 知识库进阶模型与外部导入

- [x] **双向链接引用图谱与自动保链 (`domains/library/spaces`)**
  - 解析并维护文档间 `[[Page]]` 与 `kanri-node://` 引用索引（`kb_node_links`），提供反向链接查询（`GET /api/v1/spaces/{spaceId}/nodes/{nodeId}/backlinks`）与跨目录/跨空间轻量化链接补全索引，支持节点重命名与移动后引用不失效。
- [x] **文档模板与空间蓝图 (`domains/library/spaces`)**
  - 支持空间级与全局文档模板管理及按模板创建文档；支持空间创建蓝图（预设初始目录树、默认水印模板、回收站策略与默认 ACL 模板）。
- [x] **结构化文档元数据与生命周期状态 (`domains/library/spaces`)**
  - 支持按空间定义可选结构化属性模式（负责人、文档状态：草稿/审核中/已发布/已归档、生效日期、复审周期、自定义枚举字段），支持按属性筛选与到期复审提醒。
- [ ] **外部知识库异步导入管线 (`domains/library/spaces`, `cmd/async-worker`)**
  - 支持异步导入 Markdown ZIP、Confluence Space Export 与 Notion Export，自动保留目录层级、将内嵌图片与附件上传至 CAS 并重写为 `kanri-node://` 引用，同时修正内部页面互链并产出导入报告。

## P2 — 企业身份联邦、深度安全合规与运营洞察

- [ ] **企业单点登录与目录同步 (`SSO / OIDC / SAML 2.0 / LDAP / SCIM 2.0`)**
  - 对接飞书、钉钉、企业微信、Okta、Azure AD / Entra ID、Keycloak 与 Google Workspace，支持 JIT 自动建号、角色/部门声明映射、强制 SSO 登录策略；通过 SCIM 2.0 / LDAP 实现组织架构自动同步至 `org/teams` 与离职即时封禁会话、吊销全部 PAT 及远程擦除同步终端。
- [ ] **无密码认证、受控外部访客与服务账号 (`domains/identity/*`)**
  - 支持 WebAuthn / Passkeys（FIDO2）无密码与强硬件二步认证；支持带域名限制、强制过期时间与独立 MFA 策略的外部访客账号；支持 OAuth 2.0 客户端凭证应用与非人服务账号，解耦自动化集成与员工个人账号。
- [x] **静态加密与多云 KMS 密钥驱动 (`integrations/objectstorage`, `integrations/secretreader`, `system/config`)**
  - 为 S3/R2 驱动补齐 SSE-S3 / SSE-KMS 服务端加密，为本地对象存储与数据库敏感凭据（Webhook 密钥、SMTP/SSO 密钥）提供信封加密与密钥轮换。
  - 在 AWS Secrets Manager 之外扩展 HashiCorp Vault、Azure Key Vault、GCP Secret Manager 与 Kubernetes Secret 密钥读取驱动。
- [ ] **文档密级标签、内容级 DLP 与防病毒扫描 (`domains/access/dlp`, `domains/storage/blobs`)**
  - 引入组织级文档密级标签（公开 / 内部 / 机密 / 绝密），自动联动空间/目录水印、禁止外链分享、强制下载二次验证与 IP 限制。
  - 新增可选内容级 DLP 扫描（身份证号、银行卡、密钥/Token、自定义正则与关键词策略）与上传防病毒扫描闸口（ClamAV / ICAP），支持告警、阻断或隔离状态。
- [x] **全介质水印与深度合规治理 (`domains/storage/blobs`, `domains/preview/renderer`, `system/auditstore`, `domains/site/auditquery`)**
  - 将服务端动态水印扩展至图片在线预览及可选的受控下载流（PDF/图片），消除仅 PDF 预览生效与非分享预览出错回退无水印的缺口。
  - 新增法定保留（Legal Hold）与文档 WORM 留存策略，冻结回收站自动清理与历史版本删除。
  - 为审计日志引入防篡改链式哈希摘要（Merkle/Hash Chain）与实时 SIEM 转发器（Syslog / CEF / Webhook / S3 归档）。
- [x] **组织级用量分析与安全态势汇总 (`domains/site/cluster`, `domains/library/spaces`)**
  - 新增时序容量增长快照、DAU/MAU 活跃度、热门空间/文档访问统计，以及全员 MFA 覆盖率、锁定账号趋势与全组织活跃会话治理接口。
- [ ] **原生移动推送、通知模板与企业 IM 集成 (`domains/collab/notifications`, `integrations/pushdelivery`)**
  - 完善品牌化、五语种 HTML/纯文本邮件通知模板（附带文档/评论/审批深链）、汇总摘要与免打扰时段；修复异步推送吞错导致重试失效问题。
  - 扩展原生 FCM / APNs 移动推送与企业 IM 机器人适配器（飞书、钉钉、企业微信、Slack、Microsoft Teams），支持评论提醒与审批卡片直达。

## P3 — 可选 AI 知识智能与生产交付打包体系

- [ ] **可选文档 OCR 抽取管线 (`integrations/docconverter`, `domains/search/engine`)**
  - 通过被动集成接口支持接入外部或本地 OCR 引擎，对扫描件 PDF 与图片抽取文字并自动纳入全文检索索引。
- [ ] **权限隔离混合语义检索与知识库问答 (`RAG`)**
  - 新增可选向量索引与 LLM 适配器（兼容 OpenAI API、本地 Ollama / vLLM，强制经 `outboundhttp.safe-client@1` 防 SSRF），实现关键词 + 语义混合检索与带节点/版本引用的知识库问答。
  - 所有检索召回与上下文装配强制实时通过 `acl.evaluator@1` 逐条校验，确保无权文档零泄漏；同步支持文档摘要与自动标签建议接口。
- [ ] **生产交付、多架构镜像与云原生编排 (`deploy/`, `.github/`, `backend/tools/deploygen`)**
  - 在发布流水线中启用 `localrelease -audit`（漏洞报告、CycloneDX SBOM、许可证清单）与 `-publish-feed`（签名 Ed25519 `Update Feed v1`），并推送多架构 OCI 镜像至 GHCR。
  - 补齐 `realtime-gateway`、`async-worker`、`data-maintenance`、`system-updater` 的容器镜像与安装器；固定基础镜像 Digest，前端镜像改为非 root Nginx 与 Docker `HEALTHCHECK`；增加生产 `docker-compose.yml`（含 Gotenberg / Meilisearch / Redis / PG 可选 Profile）、Kubernetes Helm Chart、零停机滚动升级、配置持久化与 Nginx/Caddy/Traefik 反向代理模板。
  - 交付跨平台官方命令行工具 `kanri-cli`，支持 CI 自动发布文档、批量上传同步与维护任务触发。
