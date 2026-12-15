---
name: lifecycle-ship-and-deploy
description: >-
  Production deployment, TLS/reverse-proxy setup, CDN cache-poisoning & session-bleed
  prevention, zero-downtime rolling upgrades, secret injection, crawler isolation (noindex),
  PWA/mobile polish, and release smoke-test skill. Activate when preparing production
  configs, Nginx/Caddy/Cloudflare rules, Docker/Helm/systemd units, or release gates.
---

# 公网部署、代理防串号、发布总闸与 Web 收官官

把代码安全送上公网与内网生产环境的最后一道总闸门，防住“CDN 缓存登录态串号”“WS/SSE 60 秒准时断线”“发版瞬间 502”与“后台被搜索引擎收录”等经典事故。

## 一、CDN / 边缘缓存防串号与安全响应头

- **带身份与隔离流绝对禁公网缓存**：凡读取 `Cookie` / `Authorization`、或命中 `/api/*`、`/storage/preview/*`、`/storage/download/*`、管理端路由的响应，强制携带 `Cache-Control: no-store`（或 `private, no-cache`）并在 CDN 规则层显式 Bypass Cache，严防将某用户的私密文档或会话响应缓存分发给他人；
- **多语言与安全响应头**：允许缓存的静态/公开资源若随编码或语言变化须正确声明 `Vary`；全站 HTTPS 配齐 `Strict-Transport-Security`、`X-Content-Type-Options: nosniff`、`frame-ancestors` / `X-Frame-Options`、`Referrer-Policy: strict-origin-when-cross-origin` 与收紧的 `CSP`。

## 二、反向代理（Nginx / Caddy / Ingress）与长连接对齐

- **同站（Same-Site）域名规划**：Web、Console 与 API 优先部署在同一主域下（同源 `/api/v1` 反代或同主域子域并对齐 `SameSite=Lax` + `Secure`），避免跨站第三方 Cookie 被 Safari ITP 静默拦截；
- **摘流时间窗对齐（防发版 `502`）**：进程停机排空等待上限必须大于 **「负载均衡 `/readyz` 摘流探测周期 + 正常请求最大耗时」**；
- **可信客户端 IP 链**：仅当连接来自显式配置的 `Trusted Proxy CIDRs` 时采信 `X-Forwarded-For / X-Real-IP`，绝不盲信客户端伪造头绕过限流与审计；
- **WS / SSE 专项参数**：反代透传 `Upgrade` / `Connection` 头、**关闭响应缓冲（`proxy_buffering off` 防止 SSE 被攒包）**、空闲读超时大于应用层心跳周期；
- **上传体积对齐**：反代 `client_max_body_size` 与后端单次/分片上传上限严格匹配，防半路截断吐出原生 HTML `413` 搞崩前端解析。

## 三、生产配置、密钥注入与滚动双兼容

- **零开发后门**：生产关闭所有调试/跳过 TLS 校验/弱口令引导开关；`/metrics` 等运维端仅监听 `127.0.0.1` 或内网受控网段；
- **密钥零入镜、零入库**：签名私钥、加密主密钥与数据库凭据通过受限权限文件（`0600`）或 KMS/Secrets Manager 注入，支持新旧双密钥平滑轮换无需全员强制重登；
- **滚动发布前向/后向双兼容**：遵循 Expand → Contract（先加可空/带默认值新字段，稳定后下一版再删旧列），确保紧急回退上一代二进制不读崩生产库。

## 四、Web 门面与移动端最后细节

- **搜索引擎隔离与分享防泄密**：管理控制台（`console`）与私密工作区路由双重配置 `robots.txt` 与 `<meta name="robots" content="noindex, nofollow">`；外链分享页绝不在未验密/受限状态下通过 Meta 或首屏 JSON 泄露私密正文与文件直链；
- **移动端与 PWA 体面**：iOS Safari 输入框字号低于 `16px` 聚焦时会强行放大页面且难恢复，移动端表单须规避；底部粘性栏预留 `env(safe-area-inset-bottom)`；补齐 Favicon、`manifest.webmanifest` 与符合产品气质的 `404` / `500` / 维护页，不暴露原始英文报错白板。

## 五、供应链审计与发版 3 分钟五步冒烟

- 发布产物经依赖漏洞调用图扫描（`govulncheck`）与 `SHA-256` 校验清单核验；
- 切流后立刻完成五步验活：① `/healthz` 与 `/readyz` 返回 `200`；② 页面与静态资源零 `404` / 零 CSP 报错；③ 登录、鉴权与退出正常；④ 预览流与 WS/SSE 握手正常；⑤ 盯紧错误率与 P99 延迟 5 分钟无尖刺。
