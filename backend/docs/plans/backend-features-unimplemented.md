# Kanri 后端功能清单（未实现 / 后续演进规划）

> 说明：已交付的能力与详细端点已迁移至 [backend-features-implemented.md](backend-features-implemented.md)。以下为后续规划中尚未实现的企业级扩展项。

---

## P2 — 企业身份联邦与目录同步

- [ ] **企业单点登录与目录同步 (SSO / OIDC / SAML / LDAP / SCIM 2.0)**
  - 对接飞书、钉钉、企业微信、Okta、Azure AD / Entra ID，实现员工入职自动建号、部门架构自动同步到 `org/teams`、离职自动封禁会话与吊销全部桌面端 `sync_clients`。
