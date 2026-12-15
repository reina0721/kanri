---
name: lifecycle-security-and-antiabuse
description: >-
  Production application security, adversarial anti-abuse, access-control/ACL audit,
  rich-text/SVG/document-preview sanitization, converter/AV sandboxing, SSRF defense,
  and webhook/auth hardening skill. Activate before shipping auth, permissions, ACLs,
  file uploads, previews, Office/OCR/ClamAV pipelines, webhooks/SSO, or public endpoints.
---

# 黑产攻防、权限越权审计与媒体沙箱安检官

上线前切换白帽黑客与风控视角，逐项封死六条生死防线；每条风险必须输出 **「攻击构造路径 → 业务危害 → 代码精确封堵动作」**，高危未封死前严禁放行。

## 一、越权与水平篡改防线（IDOR & Broken Access Control）

- **永不信任前端传来的 ID 与角色标志，界面隐藏按钮不等于安全**：
  - 逐个读写接口检查：将路径或包体中的 `spaceId` / `nodeId` / `versionId` / `shareId` / `tokenId` / `deviceId` 换成他人或无权空间的 ID 时，服务端是否在权威资源边界强制校验归属与 ACL（显式拒绝优先、继承打断与仅遍历权限不可越权读内容）？
  - **批量接口防夹带**：批量删除、移动、授权或同步提交接口，必须校验数组内**每一项**均归当前操作人授权（防 9 个合法 ID 混 1 个越权 ID）；
  - **管理面默认拒绝（Fail-Closed）**：管理端与高危写入（密钥、存储拓扑、ACL 强改、系统升级、审计导出）在服务端强制校验静态权限码 + 短期二次提权（Step-Up）。

## 二、富文本、预览渲染与凭据隔离防线（XSS & Token Isolation）

- Markdown、富文本、`.eml`/`.msg` 邮件正文、SVG 与文档预览严禁裸开 `dangerouslySetInnerHTML`；白名单净化器必须封杀 `javascript:` / `data:text/html` 外链、邮件远程追踪图及 SVG 内 `<script>`、`onload/onerror`、`foreignObject`；
- **预览流与下载流加密隔离**：用户上传原文件访问强制安全 `Content-Type`、`Content-Disposition`（`inline` 预览票据与 `attachment` 下载票据密钥/用途分离）与 `X-Content-Type-Options: nosniff`，杜绝伪装 `.html`/`.svg` 在主站同源域下脚本执行；
- 会话 Cookie 强制 `HttpOnly` + `Secure` + `SameSite`，高敏管理 `Bearer` 令牌绝不裸存 `localStorage`；所有 Cookie 写接口服务端严格校验 `Origin` / `Sec-Fetch-Site` 防 CSRF。

## 三、上传、文档转换沙箱与 SSRF 防线

- **上传与转换器沙箱**：不信客户端后缀名与 `Content-Type`，服务端验文件头魔数（Magic Bytes）与单文件/分片总字节上限；调用 LibreOffice / Gotenberg / OCR / ClamAV / 图像处理时一律使用**无 Shell 参数数组（`exec.Command`）**，设硬超时、内存/像素解压上限（防 100KB 炸成 20GB 图像解压炸弹）并隔离临时工作目录；
- **出站请求防内网穿透（SSRF）**：凡接受外部配置或用户 URL 的出站抓取（Webhook、IM 推送、OIDC/SAML/LDAP、外部知识库导入、远端文档转换），在自定义 Dialer 解析真实 IP 后拦截环回（`127.0.0.0/8`）、私网段（`10/8`、`172.16/12`、`192.168/16`）、云元数据（`169.254.169.254`）与 IPv6 本地段（防 DNS Rebinding 绕过），并限制重定向次数与响应体大小。

## 四、外部回调、稀缺/配额变更与防重放

- Webhook、OAuth/OIDC/SAML 回调与签名票据必须采用**恒定时间比较（Constant-Time HMAC / 公钥验签）**校验原始包体签名与时间戳窗口防重放；
- 涉及配额扣减、批次同步提交、一次性票据核销与稀缺标识注册，一律绑定幂等键与数据库原子条件更新，杜绝并发时间差双扣或重放。

## 五、刷量、成本耗尽与算力打死防线

- **高成本入口双层限流**：发送邮件/验证码、触发 AI RAG/Embedding、OCR 或 Office 重转换的接口，同时按来源 IP 段 + 账号/目标施加速率限制、冷却与配额上限，防黑产刷爆外部 API 账单或拖死转换池；
- **重 CPU 哈希保护**：Argon2id 验密必须加**最大并发在途信号量（In-Flight Cap）**，撞库洪峰下超限快速拒绝，防 CPU 锁死 100% 拖垮已登录用户；
- **防 ReDoS 与深层载荷**：用户或策略配置的正则采用线性时间引擎（Go RE2）或限制复杂度与超时；严格限制请求 JSON 深度与分页 `pageSize` 上限。

## 六、凭据零泄露与防篡改审计

- 数据库密码、签名私钥、对象存储密钥、PAT、会话令牌、加密主密钥与验证码原文，在任意级别（含 `DEBUG`）日志、报错响应、指标与崩溃快照中 100% 脱敏清零；
- 认证变更、提权、ACL 调整、离职封禁、DLP 隔离放行、存储热切与系统升级，全部写入不可由普通业务接口篡改的安全审计链（含操作人、目标、摘要、来源 IP 与 `requestId`）。
