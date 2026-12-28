# 卷 02：登录认证、回调断裂与线上反向代理部署全链路故障取证

[← 返回审计总纲](README.md) · [上一卷：架构背离与设计系统崩塌](01-architecture-betrayal-and-design-system-collapse.md) · [下一卷：路由卡死、伪保活与视觉几何崩坏](03-routing-keepalive-scroll-and-visual-ui-defects.md)

---

## 一、故障全景：为什么本地能勉强点进页面，一上公网服务器就“登录回调失败、反复弹回登录页、协同断流”？

针对用户反馈的 **“在线上服务器部署后登录回调失败、点击交互报错”**，我们将实时无头浏览器抓包（`http://localhost:5273` / `http://localhost:5274`）与 `deploy/`、`backend/extensions/`、`frontend/apps/web/`、`console/` 源码进行了全链路交叉核验，定位出 **7 条相互叠加的致命阻断链**。只要线上采用标准的 **公网域名 + HTTPS 反向代理（Nginx / Caddy / Cloudflare / 宝塔）+ Docker Compose** 拓扑，这 7 条缺陷会依次引爆。

| 编号 | 故障现象 | 触发条件 | 精准源码位置 | 严重度 |
|---|---|---|---|---|
| **AUTH-01** | 密码登录、注册、魔法链接、改密、协同 WS 全线返回 `403 origin_denied` | 线上设置了 `KANRI_WEB_URL` 但未额外手工覆盖 `CORS_ALLOWED_ORIGINS` | `deploy/compose/docker-compose.yml:14-18`、`backend/extensions/platform/webpolicy/internal/ingress/source.go`、`accounts/internal/session/login.go:255,452,559` | **P0 阻断** |
| **AUTH-02** | 企业 SSO（OIDC / SAML）回调 `404` 或浏览器直接裸吐 JSON 错误页；开启强制 SSO 后管理员被锁死在 Console 外 | 点击企业 SSO 登录、IdP 回调异常或反代未透传 `X-Forwarded-Proto` | `federation/internal/httpapi/handlers.go:281-326,401-492,584-614`、`oidc.go:80-126`、`apps/web/src/app/(auth)/login/page.tsx`、`console/src/features/auth/sign-in.tsx` | **P0 阻断** |
| **AUTH-03** | Passkey / WebAuthn 在线上 HTTPS 反代后 **100% 校验失败** | 后端容器运行在反代后（`r.TLS == nil`）且未在后台手动保存 `site.branding.publicBaseUrl` | `backend/extensions/domains/identity/passkeys/internal/httpapi/handlers.go:122-132` | **P0 阻断** |
| **AUTH-04** | 桌面客户端（Wails / PKCE）拉起浏览器授权直接 `404 Not Found` | 桌面端发起 `/api/v1/sync/auth/sessions` 后打开 `authorizePath` | `backend/extensions/domains/sync/desktop/internal/httpapi/auth_handlers.go:245`、`frontend/apps/web/src/app/(auth)/` | **P0 阻断** |
| **AUTH-05** | 账号密码登录接口已返回 `200` 并种下 Cookie，界面却瞬间被踢回 `/login?redirect=%2Fspaces` | 首屏未登录态 `refreshBootstrap()` 与登录成功 `router.replace()` 并发竞态 | `apps/web/src/app/(auth)/login/page.tsx:182-185`、`providers/AppProviders.tsx:156-225`、`app/(workspace)/layout.tsx:76-82` | **P0 高频复现** |
| **AUTH-06** | 线上 HTTPS Cookie 丢失、Node 独立代理跨域名 `421/403`、生产 Nginx 下 `/collab/*` CRDT WebSocket 100% 握手失败 | 线上使用 `deploy/proxy/nginx.conf`、`deploy/backend/deploy.sh` 或 `pack-standalone.mjs` 独立服务 | `sessionguard/internal/cookie/{session.go:47,117,domain.go:24-25}`、`pack-standalone.mjs:95,136,191`、`deploy/proxy/nginx.conf:49-53` | **P0 阻断** |
| **AUTH-07** | 未登录打开 `/login` 在 `200ms → 1800ms` 从中文突变为英文；魔法链接回调丢弃 `redirect` 且中英混杂 | 中文浏览器首次访问 `/login` 或点击邮件魔法链接 `/auth/magic-link?token=...` | `apps/web/src/i18n/index.ts:36-47`、`app/(auth)/auth/magic-link/page.tsx:42,80`、`providers/AppProviders.tsx:138,173` | **P1 体验崩坏** |

---

## 二、七大根因逐项代码取证与实测证据

### 2.1 `AUTH-01`：`docker-compose.yml` 的 `ADMISSION_ALLOWED_ORIGINS` 默认值陷阱导致线上全站 `403`

1. **配置断层取证**（`deploy/compose/docker-compose.yml:14-18`）：
   - 编排文件虽然提供了 `KANRI_WEB_URL` 与 `KANRI_CONSOLE_URL`，但在注入后端进程启动参数对应的环境变量时，却写成了：
     ```yaml
     KANRI_WEB_URL: ${KANRI_WEB_URL:-http://localhost:5173}
     KANRI_CONSOLE_URL: ${KANRI_CONSOLE_URL:-http://localhost:5174}
     CORS_ALLOWED_ORIGINS: ${CORS_ALLOWED_ORIGINS:-http://localhost:5173,http://localhost:5174}
     ADMISSION_ALLOWED_ORIGINS: ${ADMISSION_ALLOWED_ORIGINS:-${CORS_ALLOWED_ORIGINS:-http://localhost:5173,http://localhost:5174}}
     ```
   - 运维人员在线上 `.env` 中按直觉配置了 `KANRI_WEB_URL` 与 `KANRI_CONSOLE_URL`，只要漏配 `CORS_ALLOWED_ORIGINS` 或 `ADMISSION_ALLOWED_ORIGINS`，后端准入白名单就仍然锁死在 `http://localhost:5173,http://localhost:5174`（注意甚至连本地 `dev-scaffold` 用的 `5273/5274` 都是靠脚手架脚本专门覆盖才没炸）。
2. **后端拦截爆炸半径**：
   - `admission.AllowOrigin` 并非仅管跨域 CORS，**同源 `POST` 请求因为浏览器必带 `Origin` 头，同样会被后端强制拦截**：
     - 密码登录：`accounts/internal/session/login.go:255,452,559` → 直接返回 `403 accounts.origin_denied`；
     - 账号注册：`registration/register.go:110` → `403`；
     - 魔法链接发送：`verification/internal/magiclink/service.go:166` → `403`；
     - 邮箱验证码：`verification/internal/email/send.go:168,247` → `403`；
     - 改密与安全凭据变更：`credentials/change.go:73,143,238,468` → `403`；
     - 实时协同 WebSocket 握手：`collab/engine/internal/httpapi/handler.go:269` → `403`；
     - 实时事件流：`realtime/gateway/internal/http/stream.go:183` → `403`。

### 2.2 `AUTH-02`：企业 SSO（OIDC / SAML）回调链路四重断裂

1. **前端无 `/auth/sso/callback` 承接页，也无错误回显**：
   - 实测请求 `http://localhost:5273/auth/sso/callback` 直接返回 Next.js 默认 **`404 This page could not be found.`**。
   - 检查 `frontend/apps/web/src/app/(auth)/login/page.tsx:58-132`：仅读取 `searchParams.get('redirect')`，**完全没有读取 `ssoError`、`error`、`reason` 等回调错误参数**，也没有调用 `GET /api/v1/auth/sso/providers`（仅依赖 `/api/v1/site/config` 里的简略字段）。
2. **后端回调异常直接在浏览器顶层导航裸吐 JSON**：
   - 在 `backend/extensions/domains/identity/federation/internal/httpapi/handlers.go:401-492`（OIDC `handleOIDCCallback`）与 `584-614`（SAML ACS 回调）中，一旦发生：
     - 联邦未启用（实测访问 `/api/v1/auth/sso/test-oidc/callback?code=fake&state=fake` 直接在浏览器白屏打印 `{"error":{"code":"federation.disabled","message":"企业身份联邦功能未启用"}}`）；
     - `state` Cookie 丢失或 `SameSite` 跨站被拦；
     - IdP code 换取 token 网络超时或证书校验失败；
     - JIT 自动开户冲突（邮箱已存在、域名未白名单、席位满）；
   - 后端全部调用 `h.writeErr(w, r, ...)` 输出 `application/json`，**从未 `302` 重定向回前端 `/login?ssoError=...`**。用户在完成企业 IdP 授权跳回来的瞬间，看到的是冰冷的原始 JSON 文本。
3. **反向代理下 `redirect_uri` 退化为 `http` 导致 IdP 拒绝回调**：
   - `federation/internal/httpapi/handlers.go:281-326` 的 `publicOrigin(ctx, r)` 在后台未配置 `site.branding.publicBaseUrl` 时回退到 `requestOrigin(r)`；若外层反代未显式注入 `X-Forwarded-Proto: https`（或后端 `--trusted-proxies` 未信任反代网段导致头被剥离），生成的 OIDC `callbackURL` 变成明文 `http`，与企业 IdP（飞书 / Okta / Azure AD / Keycloak）登记的 HTTPS 回调地址不匹配，直接在 IdP 侧报错拦截。
4. **管理控制台锁死漏洞**：
   - `console/src/features/auth/sign-in.tsx` 仅实现了单一账号密码表单，**完全没有实现 SSO、Passkey 或 LDAP 登录入口**；一旦管理员在后台开启 `forceSsoLogin`（强制全员 SSO 登录），管理员自己会话过期后将无法再通过 `console/` 登录后台关闭该开关。

### 2.3 `AUTH-03`：Passkey / WebAuthn 在线上 HTTPS 反代后 100% 崩溃

核查 `backend/extensions/domains/identity/passkeys/internal/httpapi/handlers.go:122-132`：

```go
func (h *Handler) buildWebAuthnFromRequest(ctx context.Context, r *http.Request) (*webauthn.WebAuthn, error) {
    if web, err := h.buildWebAuthn(ctx); err == nil {
        return web, nil
    }
    scheme := "http"
    if r.TLS != nil {
        scheme = "https"
    }
    rawOrigin := fmt.Sprintf("%s://%s", scheme, strings.TrimSpace(r.Host))
    return newWebAuthnInstance(rawOrigin, h.rpDisplayName(ctx))
}
```

- 在几乎所有线上容器化部署（Nginx / Caddy / Traefik / Cloudflare Tunnel → `kanri-backend:30000`）中，TLS 在反向代理层终结，后端 Go 容器收到的是明文 HTTP，因此 **`r.TLS` 恒为 `nil`**。
- 该函数**既不读取受信任代理传入的 `X-Forwarded-Proto`，也不回退读取环境变量 `KANRI_WEB_URL`**！只要管理员还没进后台手动填写 `site.branding.publicBaseUrl`，`buildWebAuthnFromRequest` 构造出的 `RPOrigins` 就是 `http://<线上域名>`，而浏览器 WebAuthn API 强制要求 HTTPS Origin 并提交 `https://<线上域名>`，导致 Passkey 注册与免密登录 **100% Origin Mismatch 失败**。

### 2.4 `AUTH-04`：桌面端 PKCE 浏览器登录回调页 `/auth/desktop` 物理缺失

- 后端 `backend/extensions/domains/sync/desktop/internal/httpapi/auth_handlers.go:245` 已完整实现桌面客户端浏览器授权握手协议，创建会话后返回：
  ```json
  { "authorizePath": "/auth/desktop?session=<sessionId>" }
  ```
  并配套实现了 `GET /api/v1/sync/auth/sessions/{sessionId}`、`POST .../approve`、`POST .../deny`。
- 但在工作树重写后的 `frontend/apps/web/src/app/(auth)/` 目录下，只有 `login/`、`register/`、`auth/magic-link/`，**`/auth/desktop` 页面被彻底遗漏**（实测访问 `http://localhost:5273/auth/desktop?session=test` 返回 **`404 Not Found`**，全仓前端对 `/api/v1/sync/auth/sessions` 引用数为 **`0`**）。

### 2.5 `AUTH-05`：登录成功后 React 状态竞态将用户踢回 `/login`（实测抓包复现）

在 `walkthrough2.json` 自动化浏览器登录巡检中，输入 `xiaolin` / `rinPwd@2026` 点击提交后，`POST /api/v1/auth/login` 返回 `200 OK` 且浏览器已成功写入 `kanri_session_http` Cookie，但页面跳转到 `/spaces` 后瞬间被弹回 `/login?redirect=%2Fspaces`！

**逐行源码根因链**：
1. 用户首次打开 `/login` 时，`AppProviders.tsx:156-225` 挂载并立即异步发起未登录态 `refreshBootstrap()`（并发请求 `/api/v1/site/config`、`/api/v1/auth/session` 等）。**`refreshBootstrap` 没有任何请求代次序号（request generation ID）或 `AbortController` 保护**。
2. 用户提交登录表单，`login/page.tsx:182-185` 执行：
   ```tsx
   setSession({ authenticated: true, user: res.user })
   void refreshBootstrap()
   router.replace(redirectTo as Route)
   ```
3. 此时两处竞态同时发生：
   - React 的 `setSession(...)` 状态更新尚未在目标路由树生效，`router.replace('/spaces')` 已同步触发 `(workspace)/layout.tsx:76-82` 的守卫检查：
     ```tsx
     if (!bootstrapped) return
     if (!session.authenticated) {
       router.replace(`/login?redirect=${encodeURIComponent(pathname || '/')}`)
     }
     ```
     由于首屏 `bootstrapped` 已置为 `true` 而旧快照中 `session.authenticated` 仍为 `false`（或前一次未登录 `refreshBootstrap()` 晚于 `setSession` 返回并把 `session` 覆盖回 `{ authenticated: false }`），`WorkspaceLayout` 立即执行 `router.replace('/login?redirect=%2Fspaces')`！

### 2.6 `AUTH-06`：线上 HTTPS Cookie 双轨隔离、Node 独立代理 `Host`/TLS 缺陷与 Nginx WebSocket 断流

1. **双 Cookie 名隔离导致的反代回跳失忆**（`sessionguard/internal/cookie/session.go:47,117`）：
   - 后端根据单次请求的 `isSecureRequest(r)` 动态选择读取 `kanri_session`（HTTPS）还是 `kanri_session_http`（HTTP）。
   - `deploy/backend/deploy.sh:34,36` 默认 `--session-cookie-secure true` 且 `--trusted-proxies ''`。一旦线上反代（或 Next.js SSR 内部代理转发请求到后端时）漏传 `X-Forwarded-Proto: https`，或者后端未配置 `--trusted-proxies` 导致忽略 `X-Forwarded-Proto`，登录种下与后续请求读取的 Cookie 名称不一致，直接表现为“登录成功但刷新或回调立刻掉线”。
   - 此外 `sessionguard/internal/cookie/domain.go:24-25` 从 `SERVER_ROOT_URL` 提取 Cookie Domain 时，若环境变量带了 `https://` 协议头而非裸域名，会导致 `Domain` 属性非法被浏览器静默拒收。
2. **`pack-standalone.mjs` 独立部署代理的两处生产事故**（`frontend/apps/web/scripts/pack-standalone.mjs:95,136,191`）：
   - 第 `136` 行直接把浏览器原始 `Host` 头（`headers: { ...req.headers }`）原封不动转发给 `API_TARGET`。当线上前端与后端分离在不同子域名或经过 CDN/WAF 时，TLS SNI 是后端域名而 HTTP `Host` 是前端域名，上游 Nginx / Cloudflare 直接拒绝返回 `421 Misdirected Request` 或 `403`。
   - 第 `95`、`191` 行硬编码了 **`rejectUnauthorized: false`**，在生产环境彻底关闭了上游 TLS 证书校验，存在中间人劫持风险。
3. **生产 `deploy/proxy/nginx.conf` 漏配 `/collab/*` WebSocket 升级头**：
   - 查看 `deploy/proxy/nginx.conf:38-54`：仅对 `/api/v1/events`（其实它是 SSE 而非 WS）特殊配了缓冲关闭，而承接 `/collab/*`（Yjs CRDT 实时协同 WebSocket）的 `location /` **完全漏配了 `proxy_http_version 1.1;`、`proxy_set_header Upgrade $http_upgrade;`、`proxy_set_header Connection "upgrade";`**！
   - 这意味着只要使用仓库自带的 `deploy/proxy/nginx.conf` 上线，**全站所有文档/表格/白板的 `/collab/*` WebSocket 握手在 Nginx 层 100% 失败**。

### 2.7 `AUTH-07`：`/login` 首屏 `200ms → 1800ms` 中变英闪屏与魔法链接缺陷

1. **实测复现 `/login` 中变英跳变**：
   - 在 `zh-CN` 浏览器环境下打开 `/login`，`200ms` 截图为简体中文（`登录 Kanri · 统一文档、知识库、多维表与实时协作工作台`），`1800ms` 水合拉取完 `/api/v1/site/config` 后整个页面突变为全英文（`Sign in to Kanri · Unified docs, knowledge base, bitable, and realtime workspace`）。
   - **根因**（`frontend/apps/web/src/i18n/index.ts:36-47`）：`detectPreferredLocale(siteDefault)` 将后台站点默认语言（种子库 `defaultLocale: "en"`）排在了浏览器 `navigator.language`（`zh-CN`）**之前**！未登录访客没有个人偏好记录，理应优先匹配浏览器 `Accept-Language` / `navigator.languages`，仅在无法匹配任何受支持语种时才回退 `siteDefault`。
2. **魔法链接回调页残缺**（`frontend/apps/web/src/app/(auth)/auth/magic-link/page.tsx:42,80`）：
   - 验证成功后硬编码 `router.replace('/')`，丢弃用户原本要访问的 `?redirect=...` 深链（如受邀协作文档链接）；
   - 失败界面在英文壳子里直接拼接后端中文报错（实测渲染：`一次性登录链接无效或已过期。` + 英文按钮 `Back to sign in`）。
3. **硬编码本地开发端口泄漏**（`frontend/apps/web/src/providers/AppProviders.tsx:138,173`）：
   - `consoleUrl` 在未读取到运行时环境变量时硬编码回退 `'http://localhost:5174'`，导致线上管理员点击“管理后台”可能直接跳往访客自己电脑的 `localhost:5174`。

---

## 三、给 Antigravity（反重力）的根治修复清单

1. **收敛统一公网 Origin 推导（消除 `AUTH-01` / `AUTH-03` / `AUTH-06`）**：
   - 在 `deploy/compose/docker-compose.yml` 与后端启动入口中，让 `ADMISSION_ALLOWED_ORIGINS` 与 `CORS_ALLOWED_ORIGINS` 自动合并 `KANRI_WEB_URL` 与 `KANRI_CONSOLE_URL` 的 Origin，无需运维重复配置三遍。
   - 修复 `passkeys/internal/httpapi/handlers.go:buildWebAuthnFromRequest`：统一复用受信任代理感知的 `requestOrigin(r)`（识别 `X-Forwarded-Proto` / `Forwarded`）并在配置了 `KANRI_WEB_URL` 时优先对齐公网 Origin。
   - 修复 `deploy/proxy/nginx.conf`：添加 `map $http_upgrade $connection_upgrade` 并在 `/collab/` 与 `/` 完整透传 `HTTP/1.1`、`Upgrade`、`Connection`、`X-Forwarded-Proto`、`X-Forwarded-For`；同步修复 `pack-standalone.mjs` 的 `Host` 重写（透传 `X-Forwarded-Host` 而将上游 `Host` 设为目标 `targetUrl.host`）并移除生产 `rejectUnauthorized: false`。
2. **补齐全部认证回调页与错误闭环（消除 `AUTH-02` / `AUTH-04` / `AUTH-07`）**：
   - 后端 `federation/internal/httpapi/handlers.go` 的 OIDC/SAML 浏览器回调分支遇任何错误统一 `302` 跳回前端 `/login?ssoError=<code>&redirect=<encoded>`，绝不在浏览器顶层直出裸 JSON；登录页与 Console 登录页统一接入 `GET /api/v1/auth/sso/providers`、SSO 错误横幅及 Passkey/SSO 登录能力（防止 `forceSsoLogin` 锁死管理员）。
   - 补齐 `/auth/desktop` 桌面客户端 PKCE 浏览器授权确认页，完整对接 `GET /api/v1/sync/auth/sessions/{sessionId}` 与 `POST .../approve` / `deny`。
   - 修正 `detectPreferredLocale` 优先级为：`用户显式选择 Cookie/Storage > 已登录账号 profile.locale > 浏览器 Accept-Language / navigator.languages > siteConfig.defaultLocale > zh-Hans`，彻底消灭首屏中变英闪屏。
3. **消灭登录后状态竞态（消除 `AUTH-05`）**：
   - 在 `AppProviders.tsx` 为 `refreshBootstrap()` 增加递增 `requestSeqRef`（过期响应严禁覆盖新会话），并在 `login/page.tsx` 中等待 `await refreshBootstrap()` 确认会话上下文已原子提交后再执行 `router.replace(redirectTo)`。
