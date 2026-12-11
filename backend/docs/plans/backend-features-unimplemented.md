# Kanri 后端功能清单（未实现 / 后续演进规划）

> 说明：已交付的能力与详细端点已迁移至 [backend-features-implemented.md](backend-features-implemented.md)；跨端演进波次与依赖关系见 [iteration-roadmap.md](iteration-roadmap.md)；已确认的存量缺陷与不变量修复追踪于 [known-issues.md](known-issues.md)。

---

## P2 — 企业身份联邦、内容级防泄密与防病毒扫描

- [ ] **企业单点登录与目录同步 (`SSO / OIDC / SAML 2.0 / LDAP / SCIM 2.0`)**
  - 对接飞书、钉钉、企业微信、Okta、Azure AD / Entra ID、Keycloak 与 Google Workspace，支持 JIT 自动建号、角色/部门声明映射、强制 SSO 登录策略；通过 SCIM 2.0 / LDAP 实现组织架构自动同步至 `org/teams` 与离职即时封禁会话、吊销全部 PAT 及远程擦除同步终端。
- [ ] **无密码认证、受控外部访客与服务账号 (`domains/identity/*`)**
  - 支持 WebAuthn / Passkeys（FIDO2）无密码与强硬件二步认证；支持带域名限制、强制过期时间与独立 MFA 策略的外部访客账号；支持 OAuth 2.0 客户端凭证应用与非人服务账号，解耦自动化集成与员工个人账号。
- [ ] **内容级 DLP 扫描与上传防病毒扫描 (`domains/access/dlp`, `domains/storage/blobs`)**
  - 文档密级标签字典、空间/节点策略联动与合规复审报告导出已交付（见 [backend-features-implemented.md](backend-features-implemented.md)）；后续补充可选内容级 DLP 正文扫描（身份证号、银行卡、密钥/Token、自定义正则与关键词策略）与上传防病毒扫描闸口（ClamAV / ICAP），支持告警、阻断或隔离状态。

## P3 — 可选 AI 知识智能与生产交付打包体系

- [ ] **权限隔离混合语义检索与知识库问答 (`RAG`)**
  - 新增可选向量索引与 LLM 适配器（兼容 OpenAI API、本地 Ollama / vLLM，强制经 `outboundhttp.safe-client@1` 防 SSRF），实现关键词 + 语义混合检索与带节点/版本引用的知识库问答。
  - 所有检索召回与上下文装配强制实时通过 `acl.evaluator@1` 逐条校验，确保无权文档零泄漏；同步支持文档摘要与自动标签建议接口。
- [ ] **生产交付、多架构镜像与云原生编排 (`deploy/`, `.github/`, `backend/tools/deploygen`)**
  - 在发布流水线中启用 `localrelease -audit`（漏洞报告、CycloneDX SBOM、许可证清单）与 `-publish-feed`（签名 Ed25519 `Update Feed v1`），并推送多架构 OCI 镜像至 GHCR。
  - 补齐 `realtime-gateway`、`async-worker`、`data-maintenance`、`system-updater` 的容器镜像与安装器；固定基础镜像 Digest，前端镜像改为非 root Nginx 与 Docker `HEALTHCHECK`；增加生产 `docker-compose.yml`（含 Gotenberg / Meilisearch / Redis / PG 可选 Profile）、Kubernetes Helm Chart、零停机滚动升级、配置持久化与 Nginx/Caddy/Traefik 反向代理模板。
  - 交付跨平台官方命令行工具 `kanri-cli`，支持 CI 自动发布文档、批量上传同步与维护任务触发。
