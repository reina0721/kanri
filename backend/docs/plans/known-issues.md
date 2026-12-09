# Kanri 待修复问题与缺陷台账（Known Issues）

跨端统一缺陷与体验待修复清单，与需求路线图（`*-features-unimplemented.md`）解耦维护。每条记录以唯一编号（`ISS-xxx`）追踪影响端、严重级别、复现现象、根因定位与验收标准。

## 分级与记录约定

- **严重级别**：
  - `P0`：系统不可用、数据损坏或安全漏洞。
  - `P1`：核心功能不可用或前后端契约报错（功能阻断）。
  - `P2`：国际化（i18n）缺失、术语晦涩、界面展示异常等影响可用性的缺陷。
  - `P3`：交互引导、表单校验提示等细节体验优化。
- **状态流转**：`open`（待修复）→ `in_progress`（修复中）→ `fixed`（已修复并验证，合入时填写关联提交或日期）。
- **跨端归属**：使用标签 `web` / `console` / `backend` / `desktop-win` 标识所有需要联动的端，避免同一根因分散在多个文档中重复记录。

## 汇总索引

| 编号 | 级别 | 类型 | 影响端 | 状态 | 问题摘要 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| [ISS-001](#iss-001-web-端分享链接无法生成前后端枚举契约不一致) | `P1` | `bug` / `contract` | `web`, `backend` | `fixed` | Web 端分享链接选择「允许在线查看与下载」或「仅登录员工可访问」时均无法生成 |
| [ISS-002](#iss-002-console-精细权限治理中心未完全接入-i18n大量暴露技术命名) | `P2` | `i18n` / `ux` | `console`, `backend` | `fixed` | Console 精细权限中心大量控件、12 项原子权限与内置预设暴露英文/原始技术键 |
| [ISS-003](#iss-003-web-端个人访问令牌pat权限分配直接展示原始作用域字符串) | `P2` | `i18n` / `ux` | `web` | `fixed` | Web 端个人访问令牌（PAT）权限勾选仅展示原始 scope 字符串，未展示人类可读说明（实测暴露深层双根因，见 [ISS-010](#iss-010-web-端个人访问令牌权限文案未生效并展示语言代码)） |
| [ISS-004](#iss-004-console-首次初始化向导密码不足-8-位时校验提示不明确) | `P3` | `ux` / `validation` | `console` | `fixed` | Console 首次初始化向导超级管理员步骤密码不足 8 位时误报「请先完整填写必填项」 |
| [ISS-005](#iss-005-console-调用-requirebeareronly-高危运维审计接口存在鉴权断层) | `P1` | `auth` / `bug` | `console`, `backend` | `fixed` | 高危系统更新与审计接口强制 Bearer 鉴权，但默认 PAT 白名单不含 `admin:*` 导致 Console 无法签发有效令牌 |
| [ISS-006](#iss-006-console-系统更新控制面未开放后端已实现的自定义更新源与升级回滚能力) | `P1` | `feature-gap` / `ux` | `console` | `fixed` | Console 系统更新页仅展示 4 个只读字段，后端已实现的 7 个自定义源、校验、检查、预下载与升级回滚接口全部未接入 |
| [ISS-007](#iss-007-console-系统配置管理未完全开放基础设施初始化后只读运行时配置缺表单与回滚) | `P2` | `feature-gap` / `ux` | `console`, `backend` | `fixed` | 基础设施初始化后彻底只读无重配入口；运行时配置仅裸 JSON 且缺少修订历史/回滚、开关编辑与密钥状态页 |
| [ISS-008](#iss-008-console-后台-rbac-页面缺失角色权限绑定界面无法授权自定义运维角色) | `P2` | `feature-gap` / `rbac` | `console` | `fixed` | 后端与前端 API 已支持 `PUT /admin/rbac/roles/{id}/permissions`，但 RBAC 页面未提供角色勾选/绑定权限 UI |
| [ISS-009](#iss-009-web-端-muted-主题令牌语义冲突导致全局多处渲染浅黑色块) | `P2` | `ui` / `theme` | `web` | `fixed` | Web 端 `--muted` 被设为文字深灰色而组件按 shadcn 约定混用 `bg-muted` 与 `text-muted-foreground`，导致顶部 `Ctrl K`、搜索筛选悬停等组件出现同色浅黑色块 |
| [ISS-010](#iss-010-web-端个人访问令牌权限文案未生效并展示语言代码) | `P2` | `i18n` / `bug` | `web`, `backend` | `fixed` | PAT 权限卡片仍显示原始 `profile:read` 且说明显示字面量 `zh-Hans`（`i18next` 冒号命名空间截断 + 后端 `Catalog.Render` 返回值顺序写反） |
| [ISS-011](#iss-011-邮箱两步验证跳过发信校验与确认直接开启且无法关闭) | `P0` | `security` / `bug` / `contract` | `web`, `backend`, `console` | `fixed` | 未配置邮件服务且无验证码确认流程即可一键开启邮箱 2FA，开启后因无邮件通道与关闭接口 `purpose` 契约漂移导致彻底无法关闭甚至锁死账号 |
| [ISS-012](#iss-012-web-与-console-存在缺失-i18n-键及残留硬编码文案) | `P2` | `i18n` / `ux` | `web`, `console` | `fixed` | Web 空间切换器直接裸露 `nav.workbench` 缺失键；日/韩语局部未译、Console 登录页存在硬编码 `2FA Code`，且缺少 i18n 漏键自动守卫 |
| [ISS-013](#iss-013-站点品牌与公开运行时配置契约失配导致前端未生效) | `P1` | `contract` / `bug` / `ux` | `web`, `console`, `backend` | `fixed` | Setup 与 `site.branding` 配置的产品名等站点信息在前端完全不生效：后端 `GET /api/v1/site/config` 与 Web `PublicSiteConfig` 存在大面积结构与字段名失配，Console 亦未消费站点品牌配置 |
| [ISS-014](#iss-014-公开地址错误污染同源预览下载流导致分享预览与图片加载失败) | `P1` | `architecture` / `bug` / `ux` | `backend`, `web`, `console` | `open` | `site.branding.publicBaseUrl` 被强行拼入同源预览/下载流 URL，导致本地/内网调试下分享页 `.md` 预览误报格式不支持、已上传图片裂图且全屏灯箱空白 |
| [ISS-015](#iss-015-markdown-编辑器附件协议被清洗剥离且非图片附件交互与渲染缺失) | `P1` | `bug` / `ux` | `web` | `open` | Markdown 预览管线清洗吞掉 `kanri-node://` 导致插入图片全部裂图；非图片附件无链接解析与卡片渲染、PDF 误走图片标签，且「附件」按钮定位与副作用不清晰 |
| [ISS-016](#iss-016-资料空间水印模板前后端占位符语法不一致导致字面量泄漏) | `P2` | `contract` / `bug` | `console`, `backend` | `open` | Console 默认生成双花括号 `{{user}} · {{date}}` 而后端仅替换单花括号 `{userName}` / `{date}`，导致文档与分享预览水印显示畸形字面量 `{{user}} · {2026-12-09}` |

---

## 待修复清单

### ISS-014 公开地址错误污染同源预览下载流导致分享预览与图片加载失败

- **状态**：`open`
- **级别**：`P1`（核心预览/分享链路阻断 / 架构边界错位）
- **影响端**：`backend`、`web`、`console`
- **提出日期**：2026-12-09
- **复现现象**：
  - 管理员在初始化向导或 `site.branding` 运行时配置中填写了公开访问地址（例如示例占位域名 `https://kanri.example.com/`），随后在本地 `http://localhost:5173` 或内网环境测试时：
    - 生成分享链接并访问（如 `/share/ks_...`）：页面可拉取文件名与大小元数据，但正文预览区对纯 Markdown 文件（`.md`）误报「无法直接在线预览该格式文件」；
    - 在资料空间中点击已上传的 `.png` 图片：内联预览区展示浏览器破损图片图标，点击全屏放大弹出完全空白灯箱。
- **根因定位**：
  - **1. 后端将「带外规范域名（`publicBaseUrl`）」错误强拼进「浏览器同源流地址」**：
    - [backend/extensions/domains/storage/blobs/internal/store/store.go](../../extensions/domains/storage/blobs/internal/store/store.go#L833-L855) 签发预览流（`IssuePreviewGrant`）与下载流（`IssueDownloadGrantWithCIDRs`）时，经 [schema.go](../../extensions/domains/storage/blobs/internal/blobs/schema.go#L132-L138) 读取 `site.branding.publicBaseUrl`（回退 `SERVER_ROOT_URL`），并在 [token.go](../../extensions/domains/storage/blobs/internal/blobs/token.go#L86-L99) 拼成绝对 URL（`https://kanri.example.com/api/v1/storage/preview/{token}`）。
    - Web 端 [web/src/lib/api/client.ts](../../../web/src/lib/api/client.ts#L69-L77) 的 `resolveApiUrl` 对 `^https?://` 直接原样放行，导致浏览器在 `http://localhost:5173` 下向不可达或跨源的 `https://kanri.example.com/...` 发起 `fetch` / `<img>` 请求全部失败。本地对象存储直传/直读 [localdriver/store.go](../../extensions/integrations/objectstorage/internal/localdriver/store.go#L510-L517) 同样存在将 `publicBaseUrl` 拼死在内置 `/api/v1/storage/...` 路径前的风险。
    - 架构原则错位：动态配置 `publicBaseUrl` 只应在**脱离当前浏览器上下文的带外链接**（邮件 Magic Link、通知邮件跳转、外部系统回调、生产对外分享链接）按场景生效，绝不应强制要求本地开发/内网测试搭建域名与 Nginx 反代；浏览器已连通的同源媒体流与下载流应默认返回相对路径（`/api/v1/storage/preview/{token}`、`/api/v1/storage/download/{token}`），天然适配 `localhost` 代理、局域网 IP、单域名与多入口反代，仅在对接独立外部对象存储直链（如 S3/R2 预签名 URL）时才返回绝对 URL。
  - **2. 前端错误处理掩盖真实网络失败**：
    - [web/src/features/shares/ShareLandingPage.tsx](../../../web/src/features/shares/ShareLandingPage.tsx#L58-L75) 拉取文本/Markdown 预览流失败时在 `.catch()` 中静默吞错并将 `textContent` 置空，导致 [L107-L109](../../../web/src/features/shares/ShareLandingPage.tsx#L107-L109) 误渲染「无法直接在线预览该格式文件」（`viewer.binaryPreviewHint`）。
    - [web/src/features/preview/ImageLightbox.tsx](../../../web/src/features/preview/ImageLightbox.tsx#L114-L120) 缺少图片加载失败（`onError`）与加载态反馈，失败时内联裂图、全屏空白。
  - **3. 初始化与分享链接的公开地址引导缺位**：
    - [console/src/features/setup/index.tsx](../../../console/src/features/setup/index.tsx#L1164-L1176) 占位符为 `https://kanri.example.com`，未说明「本地测试请留空」及其精确作用范围；[console/src/features/auth/bootstrap.tsx](../../../console/src/features/auth/bootstrap.tsx#L56-L58) 则默认预填当前浏览器 `origin`；[web/src/features/shares/ShareModal.tsx](../../../web/src/features/shares/ShareModal.tsx#L102-L105) 优先使用 `publicBaseUrl` 拼接分享链接，若管理员误填未上线域名，生成的分享链接也会直接指向死链。
- **验收标准**：
  - [ ] 后端 `IssuePreviewGrant` / `IssueDownloadGrantWithCIDRs` 对内置流端点 `/api/v1/storage/{preview,download}/{token}` 默认签发同源相对路径，彻底解除与 `site.branding.publicBaseUrl` 的隐式耦合；`publicBaseUrl` 仅按场景应用于邮件 Magic Link 等带外绝对链接。
  - [ ] 即使 `site.branding.publicBaseUrl` 填入了外部域名或留空，在 `http://localhost:5173` / 内网 IP 下打开分享链接在线预览 `.md` 文档、打开空间内已上传 `.png` / `.jpg` 图片及其全屏灯箱、以及下载原文件均正常可用，不要求本地配置域名与反代。
  - [ ] [ShareLandingPage.tsx](../../../web/src/features/shares/ShareLandingPage.tsx) 区分「不支持在线预览的格式」与「内容拉取失败（网络/权限/服务异常）」，后者展示准确错误与重试入口；[ImageLightbox.tsx](../../../web/src/features/preview/ImageLightbox.tsx) 补齐加载态与失败提示。
  - [ ] `/setup`、`/bootstrap` 与 Console `site.branding` 明确标注 `publicBaseUrl` 为选填项及作用边界（仅用于带外规范链接，本地/内网调试可留空）；分享弹窗合理区分当前可访问入口与对外规范域名，避免在本地调试误产不可达死链。
  - [ ] 补齐前后端回归测试：配置外部 `publicBaseUrl` 时断言 `preview-session`、`download-session` 与 `shares/{token}/access` 返回相对流路径，且 Magic Link 仍正确拼接 `publicBaseUrl`。

---

### ISS-015 Markdown 编辑器附件协议被清洗剥离且非图片附件交互与渲染缺失

- **状态**：`open`
- **级别**：`P1`（文档图文与附件能力不可用 / 交互混乱）
- **影响端**：`web`
- **提出日期**：2026-12-09
- **复现现象**：
  - 在 Markdown 编辑器中点击工具栏「附件」上传图片（`.png`），编辑区插入 `![文件名.png](kanri-node://...)`，但右侧实时预览区显示破损图片图标。
  - 上传非图片文件（如 `download.zip`）时出现以图片语法 `![download.zip](kanri-node://...)` 展示为破损图片图标的现象，且用户不明确「附件」到底把文件存到了哪里、与空间文件树是什么关系。
- **根因定位**：
  - **1. `kanri-node://` 协议在 Markdown 预览管线中被双重剥离**：
    - [web/src/features/preview/previewHelpers.ts](../../../web/src/features/preview/previewHelpers.ts#L98-L104) 中 `transformMarkdownUrl` 仅放行 `wikilink-notfound:` 与 `wikilink-ambiguous:`，其余 URL 一律交由 `react-markdown` 的 `defaultUrlTransform`，直接把 **`kanri-node://...` 清空为 `""`**。导致 [MarkdownImage.tsx](../../../web/src/features/preview/MarkdownImage.tsx#L36-L66) 收到的 `src` 为空，从未触发 `createPreviewSession`，所有内联图片必裂图。
    - [web/src/features/preview/previewSanitizeSchema.ts](../../../web/src/features/preview/previewSanitizeSchema.ts#L12-L18) 仅将 `'kanri-node'` 加入 `protocols.src`，遗漏了 `protocols.href`，导致非图片附件链接 `[name](kanri-node://...)` 会被 `rehype-sanitize` 直接剥掉 `href` 属性变为不可点击的纯文本。
  - **2. 非图片附件与 PDF 缺少对应的 `kanri-node://` 渲染与点击处理**：
    - [web/src/features/preview/MarkdownLink.tsx](../../../web/src/features/preview/MarkdownLink.tsx#L13-L56) 未解析 `parseKanriNodeUri(href)`，点击非图片附件链接不会打开对应节点或触发受控下载，而是错误路由到 `/kanri-node://...`（404）。
    - [web/src/features/editor/useEditorFileUpload.ts](../../../web/src/features/editor/useEditorFileUpload.ts#L57-L65) 对 PDF 插入 `![name.pdf](kanri-node://...)`，但 [MarkdownPreview.tsx](../../../web/src/features/preview/MarkdownPreview.tsx#L142-L147) 的 `isPdfSrc(props.src)` 按 URL 后缀判定，而 `kanri-node://<spaceId>/<nodeId>` 无 `.pdf` 后缀，导致 PDF 同样误落 `MarkdownImage` 渲染为破损图片。
    - `MarkdownImage` 对指向非图片节点的 `![...](kanri-node://...)` 也没有按真实 `mimeType` 自动降级为附件卡片，一旦编辑区存在带 `!` 的非图片节点引用就会渲染为破损 `<img>`。
  - **3. 「附件」按钮产品语义模糊、上传副作用隐蔽**：
    - [web/src/features/editor/MarkdownToolbar.tsx](../../../web/src/features/editor/MarkdownToolbar.tsx#L113-L132) 与 [L379-L396](../../../web/src/features/editor/MarkdownToolbar.tsx#L379-L396) 的按钮提示仍沿用旧版文案「附件管理器」（`toolbar.imageTooltip`），实际点击直接弹出系统文件选择器而非附件管理面板，且未在文案或交互上区分「插入图片」与「插入文件附件」，插入片段也未做换行分隔。
    - [web/src/lib/api/assets.ts](../../../web/src/lib/api/assets.ts#L38-L66) 直接在当前文档同级目录创建带毫秒时间戳前缀的可见节点（`${Date.now()}-${file.name}`），既未向用户说明文件落盘位置，也会直接污染侧边栏目录树（且未同步刷新树状态）。
- **验收标准**：
  - [ ] 在 [previewHelpers.ts](../../../web/src/features/preview/previewHelpers.ts#L98-L104) 与 [previewSanitizeSchema.ts](../../../web/src/features/preview/previewSanitizeSchema.ts#L12-L18) 中同时安全放行 `kanri-node://`（覆盖 `src` 与 `href`），确保图片与非图片附件 URI 完整抵达渲染组件。
  - [ ] 图片类附件插入 `![name](kanri-node://...)` 后在编辑器实时预览与阅读视图正常显示（同时结合 `ISS-014` 相对流路径确保本地与生产均可加载）；非图片附件（如 `.zip`、Office、PDF 等）统一按链接语法 `[name](kanri-node://...)` 插入并补齐换行隔离。
  - [ ] [MarkdownLink.tsx](../../../web/src/features/preview/MarkdownLink.tsx) 识别 `kanri-node://` 并渲染为带文件图标的附件链接/芯片，点击可跳转节点详情或发起受控下载；[MarkdownImage.tsx](../../../web/src/features/preview/MarkdownImage.tsx) 在解析到的 `session.mimeType` 非图片（或为 PDF）时自动降级为附件卡片/PDF 预览，杜绝非图片展示为破损 `<img>`。
  - [ ] 明确「附件」功能定位与工具栏提示（修正误导性的「附件管理器」文案，说明上传将作为当前空间文件节点保存并引用，同步更新侧边栏目录或规划独立附件归档目录）。
  - [ ] 补齐 Markdown 预览与编辑上传单元测试，覆盖图片、`.zip` 压缩包与 `.pdf` 附件经 `kanri-node://` 插入并经 `MarkdownPreview` 渲染的完整链路。

---

### ISS-016 资料空间水印模板前后端占位符语法不一致导致字面量泄漏

- **状态**：`open`
- **级别**：`P2`（前后端契约不一致 / 视觉缺陷）
- **影响端**：`console`、`backend`
- **提出日期**：2026-12-09
- **复现现象**：
  - 开启资料空间防泄密水印后，文档阅读页、图片预览与公开分享页的水印平铺文字全部显示为 `{{user}} · {2026-12-09}`，用户名占位符未被替换，且日期两侧残留多余花括号。
- **根因定位**：
  - 后端 [backend/extensions/domains/library/spaces/internal/spaces/watermark.go](../../extensions/domains/library/spaces/internal/spaces/watermark.go#L9-L45) 定义的合法占位符为**单花括号** `{userName}`、`{uid}`、`{email}`、`{date}`、`{timestamp}`、`{spaceName}`、`{fileName}`。
  - Console 空间表单 [console/src/features/spaces/index.tsx](../../../console/src/features/spaces/index.tsx#L42-L132) 却默认填入并向管理员提供**双花括号且命名不同的变量** `['{{user}}', '{{email}}', '{{uid}}', '{{date}}', '{{ip}}']`（默认模板 `'{{user}} · {{date}}'`）。
  - 后端 `strings.NewReplacer` 替换时仅命中内层 `{date}` 生成 `{2026-12-09}`，而 `{{user}}` 与 `{userName}` 不匹配导致原文透出。
- **验收标准**：
  - [ ] 统一前后端水印占位符语法（以 `{userName}`、`{uid}`、`{email}`、`{date}`、`{timestamp}`、`{spaceName}`、`{fileName}` 为单一事实源），修正 Console [spaces/index.tsx](../../../console/src/features/spaces/index.tsx) 默认模板、快捷变量按钮与本地示例预览，移除后端未支持的 `{{ip}}` 或补齐后端变量。
  - [ ] 后端 `RenderWatermarkTemplate` 对存量已保存的双花括号模板（`{{user}}`、`{{date}}`、`{{email}}`、`{{uid}}`）做向后兼容归一化，确保既有空间立即恢复正常显示。
  - [ ] 补齐前后端水印渲染单元测试，断言常见模板输出不含残留的 `{` / `}` 占位符字面量。

## 已完成清单

### ISS-001 Web 端分享链接无法生成（前后端枚举契约不一致）

- **状态**：`fixed`（2026-12-07）
- **级别**：`P1`（核心功能阻断）
- **影响端**：`web`、`backend`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在 Web 用户端打开任意文档的「分享链接」弹窗。
  - 访问权限选择「允许在线查看与下载」，访问范围无论选择「仅登录员工可访问」还是「持链接的任何人可访问」，点击「生成链接」均失败并提示 `提交的请求参数或查询条件无效。`（HTTP 422 `spaces.invalid_input`）。
- **根因定位**：
  - 后端 [backend/extensions/domains/library/spaces/api/types.go](../../extensions/domains/library/spaces/api/types.go#L37-L41) 与校验逻辑 [backend/extensions/domains/library/spaces/internal/store/mutations.go](../../extensions/domains/library/spaces/internal/store/mutations.go#L1092-L1109) 定义的合法枚举为：
    - `mode`：`preview_only` | `preview_and_download`
    - `accessScope`：`internal` | `public`
  - Web 前端此前在 [web/src/features/shares/ShareModal.tsx](../../../web/src/features/shares/ShareModal.tsx)、[web/src/lib/api/shares.ts](../../../web/src/lib/api/shares.ts)、[web/src/lib/api/types.ts](../../../web/src/lib/api/types.ts) 与 [web/src/features/shares/ShareLandingPage.tsx](../../../web/src/features/shares/ShareLandingPage.tsx) 中使用了漂移值 `preview_download` 与 `authenticated`，同时有效分享列表直接拼接了原始英文 `{link.accessScope} · {link.viewCount ?? 0} views`。
- **修复摘要**：
  - 统一 Web 前端 `ShareMode` / `ShareAccessScope` 枚举为 `preview_only` / `preview_and_download` 与 `internal` / `public`，并在 5 语种 locale 中补齐有效分享列表的范围与浏览次数文案。
  - 新增 [web/src/features/shares/__tests__/ShareModal.test.tsx](../../../web/src/features/shares/__tests__/ShareModal.test.tsx) 覆盖全部 4 种权限与范围组合及负向断言（确保历史漂移枚举不再出现）。
- **验收标准**：
  - [x] 统一前端分享枚举为 `preview_only` / `preview_and_download` 与 `internal` / `public`，与后端 OpenAPI 契约完全对齐。
  - [x] 4 种「访问权限 × 访问范围」组合载荷与落地页下载判定均已对齐后端契约。
  - [x] 有效分享列表中的访问范围与浏览次数使用当前语言文案展示。
  - [x] 补齐 `ShareModal` 单元测试覆盖 4 种组合与负向断言。

---

### ISS-002 Console 精细权限治理中心未完全接入 i18n，大量暴露技术命名

- **状态**：`fixed`（2026-12-07）
- **级别**：`P2`（i18n 缺失 / 可用性缺陷）
- **影响端**：`console`、`backend`、`web`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在管理控制台进入「精细权限中心」（`/acl`）并选择简体中文，页面大面积出现中英混排、重复预设键（如 `online_viewer (online_viewer)`）、裸露 12 项原始能力键与裸 UUID（`user: 01a25123-...`）。
- **根因定位**：
  - [console/src/features/acl/index.tsx](../../../console/src/features/acl/index.tsx) 此前直接硬编码英文文案并渲染原始枚举字符串；后端 [backend/extensions/domains/access/acl/internal/engine/engine.go](../../extensions/domains/access/acl/internal/engine/engine.go#L259-L320) 的 `BuiltinPresets` 返回纯领域键（`Name: "online_viewer"`），前端直接拼接 `{p.name} ({p.key})`。
- **修复摘要**：
  - 新增 [console/src/lib/acl-i18n.ts](../../../console/src/lib/acl-i18n.ts)，提供 12 项原子能力、7 套内置预设、主体类型、允许/拒绝语义及用户/部门/资料空间名称反查辅助函数，并重写 [console/src/features/acl/index.tsx](../../../console/src/features/acl/index.tsx) 全部 3 个标签页与 Explain 面板。
  - 同步在 Console 5 语种 locale 与 Web [web/src/features/acl/AclDrawer.tsx](../../../web/src/features/acl/AclDrawer.tsx) 中补齐内置预设本地化展示。
- **验收标准**：
  - [x] Console 5 语种 locale 补齐精细权限中心全部静态文案、12 项原子能力名称与说明、7 套内置预设名称与说明、Allow/Deny 语义及 Explain 诊断面板文案。
  - [x] 内置权限预设下拉与卡片优先展示本地化人类可读名称（自定义预设则展示用户自定义名称），不再出现 `online_viewer (online_viewer)`。
  - [x] 已生效规则列表与 Explain 结果将 `user` / `team` 主体反查为员工姓名（邮箱）或部门名称展示，避免裸露 UUID。
  - [x] 5 语种 locale 键集完成 100% 校验对齐。

---

### ISS-003 Web 端个人访问令牌（PAT）权限分配直接展示原始作用域字符串

- **状态**：`fixed`（2026-12-07）
- **级别**：`P2`（i18n / 可读性缺陷）
- **影响端**：`web`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在 Web 用户端进入「个人与桌面同步设置 → 访问令牌 (PAT)」（`/settings`），权限勾选区域直接列出 `profile:read`、`spaces:read`、`files:preview` 等原始作用域字符串，且有效期天数输入框缺少字段标题与单位说明。
- **根因定位**：
  - 后端 `GET /api/v1/pats/scopes`（[backend/extensions/domains/identity/pats/internal/http/handler.go](../../extensions/domains/identity/pats/internal/http/handler.go#L301-L336) 与 [zh-Hans.json](../../extensions/domains/identity/pats/internal/locales/zh-Hans.json#L16-L26)）已按请求 `Accept-Language` 返回本地化 `description`，但 [web/src/features/settings/SettingsPage.tsx](../../../web/src/features/settings/SettingsPage.tsx) 此前仅渲染了原始 `sc.scope`。
- **修复摘要**：
  - 改造 [web/src/features/settings/SettingsPage.tsx](../../../web/src/features/settings/SettingsPage.tsx) 权限选择区与已签发令牌列表，展示面向普通员工的本地化标题与后端 `sc.description`（技术标识降级为辅助展示），并为令牌名称与有效期补齐 `<Label>`。
  - 5 语种 `web/src/locales/*/kanri.json` 补齐 `settings.patScopes.*` 及表单标签文案。
- **验收标准**：
  - [x] 每个 PAT 权限项展示面向普通用户的本地化名称与说明（利用后端返回的 `sc.description` 并在前端 locale 补齐简洁标题，原始 `scope` 仅作为次要辅助标识）。
  - [x] 为「令牌名称」与「有效期（天）」输入框补齐清晰的字段标签。
  - [x] 已签发令牌列表中的权限标签同步展示友好名称。

---

### ISS-004 Console 首次初始化向导密码不足 8 位时校验提示不明确

- **状态**：`fixed`（2026-12-07）
- **级别**：`P3`（表单校验与交互体验）
- **影响端**：`console`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在管理控制台首次初始化向导第 3 步「超级管理员」（`/setup`），用户填满所有字段但初始密码少于 8 位时，点击「下一步」弹出 `请先完整填写当前步骤的必填项`，导致用户误以为仍有空白字段未填。
- **根因定位**：
  - [console/src/features/setup/index.tsx](../../../console/src/features/setup/index.tsx) 中 `handleNext()` 此前未细分 Setup Token、邮箱、用户名长度（`>= 2`）与密码长度（`>= 8`）校验失败原因，密码输入框亦未展示最小长度说明。
- **修复摘要**：
  - 在 [console/src/features/setup/index.tsx](../../../console/src/features/setup/index.tsx) 为超级管理员步骤拆分精确校验错误提示，并在密码输入框补充占位文案与长度提示；同步更新 Console 5 语种 locale。
- **验收标准**：
  - [x] 密码输入框通过 placeholder 与 helper text 明确提示「至少 8 位」。
  - [x] `handleNext()` 针对邮箱格式无效、用户名少于 2 位、密码少于 8 位、两次密码不一致、缺少 Setup Token 分别给出精确的本地化错误提示。
  - [x] 5 语种 locale 同步新增对应校验提示文案。

---

### ISS-005 Console 调用 `RequireBearerOnly` 高危运维/审计接口存在鉴权断层

- **状态**：`fixed`（2026-12-07）
- **级别**：`P1`（高危运维功能阻断 / 鉴权断层）
- **影响端**：`console`、`backend`
- **提出日期**：2026-12-07
- **复现现象**：
  - 后端将系统更新写操作与合规审计日志接口保护在 `RequireBearerOnly` 门禁下，显式拒绝浏览器 Cookie 会话与 PAT；Console 此前尝试通过 `createCompliancePAT` 申请 `['admin:read', 'admin:write']` PAT，在默认部署下直接返回 `pats.invalid_scope`。
- **根因定位**：
  - `RequireBearerOnly`（[sessionguard/internal/guard/modern.go](../../extensions/platform/sessionguard/internal/guard/modern.go)）有意拒绝 Cookie 与 `kr_pat_` PAT，只接受直连主存储的会话 Bearer Token；[backend/extensions/domains/identity/pats/internal/config/config.go](../../extensions/domains/identity/pats/internal/config/config.go#L16-L28) 中 `DefaultAllowedScopes` 不含 `admin:*`。
- **修复摘要**：
  - 后端新增 `POST /api/v1/auth/elevated-bearer`（[elevated.go](../../extensions/domains/identity/accounts/internal/session/elevated.go)、[login.go](../../extensions/domains/identity/accounts/internal/http/login.go)），要求已登录会话主体重新输入当前密码（拒绝 PAT 调用，接入登录限流与 `accounts.elevated_bearer.issue` 审计），签发 15 分钟短时会话 Bearer Token 并设置 `Cache-Control: no-store`，同步更新 [http-and-auth.md](../specs/http-and-auth.md#2-authentication-modes)。
  - Console 移除失效的 `createCompliancePAT`，新增可复用高危解锁条 [elevated-bearer-bar.tsx](../../../console/src/components/elevated-bearer-bar.tsx) 并接入合规审计、系统更新与基础设施重配页面。
- **验收标准**：
  - [x] 确立并实现基于密码二次验证的管理员 15 分钟短时提权 Bearer Token 端点，保持 `RequireBearerOnly` 零降级。
  - [x] 具备对应 RBAC 权限的管理员在默认部署下可通过 Console 密码提权后调用审计、系统更新与基础设施重配接口。
  - [x] 补齐 [elevated_test.go](../../extensions/domains/identity/accounts/internal/session/elevated_test.go) 与 [output_test.go](../../extensions/domains/identity/accounts/internal/http/output_test.go) 单元及 HTTP 边界测试（含 PAT 拒绝、错误密码拒绝与无 Cookie 泄露断言）。

---

### ISS-006 Console 系统更新控制面未开放后端已实现的自定义更新源与升级/回滚能力

- **状态**：`fixed`（2026-12-07）
- **级别**：`P1`（核心运维能力未接入）
- **影响端**：`console`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在 Console「系统配置与更新 → 系统更新状态」（`/system`）中，仅展示 4 个英文只读字段，未接入后端已实现的 7 个自定义更新源、校验、检测、预下载、升级回滚与历史记录接口。
- **根因定位**：
  - 后端 [backend/extensions/domains/site/systemupdate/internal/httpapi/handler.go](../../extensions/domains/site/systemupdate/internal/httpapi/handler.go#L125-L340) 与 [service.go](../../extensions/domains/site/systemupdate/internal/control/service.go#L67-L160) 已完整提供 8 个接口，但 Console 此前仅封装了 `/status`。
- **修复摘要**：
  - 在 [console/src/lib/admin-api.ts](../../../console/src/lib/admin-api.ts) 补齐全部 7 个缺失的系统更新 API 封装与类型定义。
  - 新增 [console/src/features/system/system-update-panel.tsx](../../../console/src/features/system/system-update-panel.tsx)，接入 `ElevatedBearerBar`、3 种运行模式（`disabled` / `advisory` / `managed`）本地化说明、自定义更新源编辑与验签测试、版本检查、预下载（Stage）、带二次确认的升级/回滚以及历史操作记录表。
- **验收标准**：
  - [x] 在 `admin-api.ts` 补齐全部 7 个缺失的系统更新接口封装（接入 ISS-005 提权 Bearer 鉴权）。
  - [x] 在 `/system`「系统更新」页签开放状态模式引导、自定义更新源编辑与验证、版本检查与预下载、托管模式二次确认升级/回滚与操作历史表格。

---

### ISS-007 Console 系统配置管理未完全开放（基础设施初始化后只读、运行时配置缺表单与回滚）

- **状态**：`fixed`（2026-12-07）
- **级别**：`P2`（运维能力不完整 / 交互体验）
- **影响端**：`console`、`backend`
- **提出日期**：2026-12-07
- **复现现象**：
  - `/system` 顶部基础设施卡片初始化后永久只读；运行时配置仅裸 JSON 且缺少修订历史与回滚；功能开关无法编辑；密钥状态未展示。
- **根因定位**：
  - 后端 [setup/internal/httpapi/handler.go](../../extensions/domains/site/setup/internal/httpapi/handler.go#L155-L243) 仅限首次 Setup Mode 调用；`runtimeconfig` 的修订历史/回滚、`feature-flags` 的 `PATCH` 与 `secrets` 查询接口此前均未接入 Console。
- **修复摘要**：
  - 后端契约与系统层：扩展 [contracts/infra/setup/setup.go](../../contracts/infra/setup/setup.go) 增加 `InfrastructureConfigStore` 脱敏读/保留密钥探针/原子写契约；在 [config_file.go](../../extensions/system/config/internal/store/config_file.go) 实现脱敏读取、空密钥继承与环境变量覆盖检测；新增独立运行态单元 `domains.setup.admin-http`（[admin_handler.go](../../extensions/domains/site/setup/internal/httpapi/admin_handler.go)）暴露脱敏读取、三项连通性测试及强制全探针校验的 `PUT /api/v1/admin/system/infrastructure`（含审计事件，不进入 Setup Mode）。
  - Console 控制台：新增 [runtime-config-panel.tsx](../../../console/src/features/system/runtime-config-panel.tsx)（Schema 驱动表单 + JSON 视图切换 + 修订历史与回滚）、[secrets-panel.tsx](../../../console/src/features/system/secrets-panel.tsx)（脱敏巡检与按需显隐）、[infra-reconfig-dialog.tsx](../../../console/src/features/system/infra-reconfig-dialog.tsx)（数据库/缓存/S3 受控重配、探针验证、环境变量覆盖与不自动迁移提示、重启生效提示），并在 [system/index.tsx](../../../console/src/features/system/index.tsx) 增加功能开关在线编辑弹窗与 5 语种 i18n。
- **验收标准**：
  - [x] 「运行时配置」页签基于后端 `schemas` 渲染结构化表单（保留 JSON 高级视图切换），并接入修订历史列表与一键回滚。
  - [x] 「功能开关」支持在线修改启用开关与灰度百分比，补齐 5 语种 i18n 文案。
  - [x] 接入「密钥状态」只读巡检面板（`GET /api/v1/admin/secrets/{resource}`）。
  - [x] 后端补齐受 `RequireBearerOnly("admin.runtimeconfig.write")` 保护的运行态基础设施重配与连通性测试接口及单元测试（[config_file_test.go](../../extensions/system/config/internal/store/config_file_test.go)、[admin_handler_test.go](../../extensions/domains/site/setup/internal/httpapi/admin_handler_test.go)），并在 `/system` 开放受控变更与重启生效引导。

---

### ISS-008 Console 后台 RBAC 页面缺失角色权限绑定界面，无法授权自定义运维角色

- **状态**：`fixed`（2026-12-07）
- **级别**：`P2`（权限管理闭环缺失）
- **影响端**：`console`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在 Console「后台角色与 RBAC」（`/rbac`）中，管理员可创建自定义角色但无法为其绑定/解绑权限，导致自定义角色始终为空权限角色。
- **根因定位**：
  - 后端 [rbac/extension.json](../../extensions/domains/identity/rbac/extension.json#L159-L169) 与前端 `adminAPI.setRolePermissions` 均已就绪，但 [console/src/features/rbac/index.tsx](../../../console/src/features/rbac/index.tsx) 未提供权限配置 UI。
- **修复摘要**：
  - 新增 [console/src/lib/rbac-i18n.ts](../../../console/src/lib/rbac-i18n.ts) 为全部后端 `admin.*` 权限码提供按模块分组与 5 语种本地化说明。
  - 在 [console/src/features/rbac/index.tsx](../../../console/src/features/rbac/index.tsx) 为非 `super_admin` 角色增加「配置权限」弹窗（模块分组多选保存至 `PUT /api/v1/admin/rbac/roles/{roleId}/permissions`），锁定内置 `super_admin` 防止误删或误清空，并本地化权限码卡片展示。
- **验收标准**：
  - [x] 角色卡片新增「配置权限」弹窗，按模块分组展示人类可读权限说明并支持勾选保存。
  - [x] 权限码列表支持本地化友好名称展示，并保护内置 `super_admin` 角色防止误删或误清空权限。
  - [x] 专用 MongoDB 8 副本集与 Chromium 验证同一员工会话的权限变更：仅有读取权限时保存返回 403；管理员在 RBAC 页面为该自定义角色授予 `admin.system_update.manage` 后，员工可在系统更新页保存并回读新渠道。[浏览器端到端测试](../../tests/compat/console_update_role_test.go)

---

### ISS-009 Web 端 muted 主题令牌语义冲突导致全局多处渲染浅黑色块

- **状态**：`fixed`（2026-12-09）
- **级别**：`P2`
- **影响端**：`web`
- **提出日期**：2026-12-09
- **修复前现象与根因**：快捷键徽标和筛选按钮悬停时，背景与前景使用相同的文字色，浅色和深色主题下均难以辨认。
- **修复摘要**：恢复 `--muted` 的表面色语义，使旧表面色别名指向同一变量；文字与边框分别使用前景色和边框色。原扫描的 78 处候选包含名称前缀匹配，实际使用独立背景工具类的有 20 个文件、35 处。
- **验收**：
  - [x] 浅色和深色下，浏览器实测快捷键与筛选按钮悬停态的对比度分别为 4.81:1 和 5.59:1。
  - [x] 回归测试以 4.5:1 为下限，覆盖明暗主题及打印样式中的卡片、弹出层和背景。[主题样式](../../../web/src/index.css) · [对比度测试](../../../web/src/theme-tokens.test.ts)

---

### ISS-010 Web 端个人访问令牌权限文案未生效并展示语言代码

- **状态**：`fixed`（2026-12-09）
- **级别**：`P2`
- **影响端**：`web`、`backend`
- **提出日期**：2026-12-09
- **修复前现象与根因**：PAT 名称中的冒号被 i18next 解释为命名空间分隔符。服务端误把翻译目录返回的语言代码当作权限说明，界面因此显示 `profile:read` 和 `zh-Hans`。
- **修复摘要**：Web 在 PAT 权限名称查询中按字面量解析冒号，并在语言切换时重新读取说明。服务端返回所选语言的说明文本。用户菜单与设置页采用统一名称。
- **验收**：
  - [x] 权限选择卡片与已签发令牌展示本地化权限名称；五种语言均有覆盖。[设置页测试](../../../web/src/features/settings/__tests__/SettingsPage.test.tsx)
  - [x] `GET /api/v1/pats/scopes` 在请求语言下返回权限说明。[HTTP 测试](../../extensions/domains/identity/pats/internal/http/handler_test.go)

---

### ISS-011 邮箱两步验证跳过发信校验与确认直接开启且无法关闭

- **状态**：`fixed`（2026-12-09）
- **级别**：`P0`
- **影响端**：`web`、`backend`、`console`
- **提出日期**：2026-12-09
- **修复前现象与根因**：旧接口直接启用邮箱验证，既未复核密码，也未验证投递。关闭操作的验证码用途在两端拼写不同。用户因此可能退出后无法登录。
- **修复摘要**：邮箱登记分为密码复核、真实投递和验证码确认。两端读取有效邮件配置的就绪状态；邮件不可用时提供本地化说明。后台提供 SMTP 配置和测试发信入口。内置超级管理员可在员工页经提权、确认和审计重置其他账号的因子。
- **验收**：
  - [x] 缺少配置或投递失败时不会启用因子。邮件配置就绪后，只有向当前绑定邮箱发送的登记验证码可以完成确认；自助关闭使用 `delete-email-2fa`。
  - [x] 重置撤销旧会话与因子，并支持使用同一请求 ID 重试。启用全员 MFA 的站点要求员工重新登记后登录，其他站点允许密码登录。[认证契约](../specs/http-and-auth.md) · [升级说明](../changelog/upgrades/v1-email-factor-enrollment.md)
  - [x] 本地 SMTP 收件器与完整 HTTP 服务覆盖绑定、关闭、重置和重新登录，并分别运行于 SQLite 同库、SQLite 分库和 MongoDB 副本集同库部署。[集成测试](../../tests/compat/factor_recovery_test.go) · [控制台重置测试](../../../console/src/features/users/factor-reset.test.tsx)

---

### ISS-012 Web 与 Console 存在缺失 i18n 键及残留硬编码文案

- **状态**：`fixed`（2026-12-09）
- **级别**：`P2`
- **影响端**：`web`、`console`
- **提出日期**：2026-12-09
- **修复前现象与根因**：空间切换器引用了缺失键；日语和韩语仍有英文版本标签、监控术语，Console 的二次验证标签写死为英文。已有语言包键集合校验无法识别所有语种同时遗漏的调用键。
- **修复摘要**：空间切换器复用已有工作台译文，补齐版本、监控与验证文案。两端测试命令均使用 i18next-cli 核对静态调用，并校验五种语言的键集合。
- **验收**：
  - [x] 两端五语资源、静态引用以及 PAT 动态权限名称分别有测试覆盖。[Web 检查配置](../../../web/i18next.config.ts) · [Console 检查配置](../../../console/i18next.config.ts)

---

### ISS-013 站点品牌与公开运行时配置契约失配导致前端未生效

- **状态**：`fixed`（2026-12-09）
- **级别**：`P1`
- **影响端**：`web`、`console`、`backend`
- **提出日期**：2026-12-09
- **修复前现象与根因**：公开配置的品牌字段位于响应根部，旧客户端却尝试从嵌套对象读取。认证、预览、PAT 与功能字段也存在命名漂移。Console 使用静态品牌，初始化写入失败时没有提示。
- **修复摘要**：以公开接口 OpenAPI 生成两端共用的 TypeScript 类型。Web 的登录、顶栏和公开分享页、Console 的登录和侧边栏，以及浏览器标题和图标，读取同一份配置。无个人语言偏好时使用站点默认语言。Console 保存或回滚后重新读取公开配置，初始化品牌写入失败会提示管理员。
- **验收**：
  - [x] 两端读取 Go HTTP 处理器验证的公共配置样例，覆盖品牌、公告、认证、存储、PAT、预览、实时连接与功能字段。[OpenAPI](../../extensions/domains/site/runtimeconfig/openapi.yaml) · [服务端响应测试](../../extensions/domains/site/runtimeconfig/internal/http/public_site_test.go)
  - [x] 页面展示配置的品牌、标语、页脚和支持邮箱。使用真实后端和两个独立浏览器会话，验证了 Console 保存和回滚后，匿名 Web 登录页刷新即显示对应站点名称和标题。[Web 契约测试](../../../web/src/lib/api/siteConfig.test.ts) · [Console 浏览器测试](../../../console/src/lib/site-config.test.tsx)
