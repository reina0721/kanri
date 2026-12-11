# Kanri Web 管理控制台功能清单（待实现）

> 说明：已交付的控制台治理与运维能力见 [console-features-implemented.md](console-features-implemented.md)；跨端演进波次与优先级见 [iteration-roadmap.md](iteration-roadmap.md)；已确认的存量契约与交互缺陷追踪于 [known-issues.md](known-issues.md)。

---

## P1 — 企业级身份联邦配置台

- [ ] **企业身份联邦与目录同步配置台**
  - 新增 SSO / IdP 配置向导（OIDC、SAML 2.0、LDAP/AD、SCIM 2.0 令牌与同步日志）、属性与部门自动映射规则、外部访客账号与 OAuth 2.0 服务账号管理。
  - 补齐后端已有的自助注册策略（`PUT /api/v1/admin/auth/registration-policy`）与员工账号归档策略管理界面。

## P2 — 可选 AI 引擎管理台

- [ ] **AI 知识引擎管理台**
  - OCR 引擎探活与配置已交付于系统诊断中心（见 [console-features-implemented.md](console-features-implemented.md)）；后续补充可选向量索引与 LLM 端点配置、连通性测试、按空间启用白名单、调用配额与脱敏策略管理界面。
