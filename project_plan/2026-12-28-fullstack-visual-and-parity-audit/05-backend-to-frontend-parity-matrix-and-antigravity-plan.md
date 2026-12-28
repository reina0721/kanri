# 卷 05：后端 659 接口 vs 前端/控制台能力差距全量矩阵与 Antigravity（反重力）根治执行蓝图

[← 返回审计总纲](README.md) · [上一卷：六大套件伪协同与交互报错](04-six-suites-interaction-and-fake-crdt-audit.md) · [对照 2026-12-25 现行权威总契约](../2026-12-25-feishu-notion-office-paradigm/README.md)

---

## 一、为什么“后端功能明明实现了好多，前端功能却少得可怜”？

我们将后端 OpenAPI 权威锁表 `backend/docs/specs/surface-lock.json`（共 **659** 条唯一 HTTP 路由）及 `backend/docs/plans/{backend-features-implemented.md,web-features-implemented.md,console-features-implemented.md}`，与当前工作树的 `frontend/apps/web/src/**` 和 `console/src/**` 进行了全量 AST / 路径模式交叉比对（已剔除 `tables-sheets/api.ts` 中通过 `${basePath(spaceId, nodeId)}/...` 间接拼接的 Bitable/Sheet 子路径误报）。

审计结果证实：**后端微内核与全部业务扩展（身份认证、双轨空间治理、同步批次撤回、智能链接解析、组织汇报线、团队自助管理、分享附件白名单、离线变更调和、多存储组运维等）均已扎实落盘并通过契约锁定，但前端在未提交的 Next.js 仓促重写中既丢掉了旧 Web 已交付的大批业务抽屉/页面，又漏接了数十条后端核心接口。**

---

## 二、后端已实现但 Web 工作台（`frontend/apps/web`）完全未接入的能力矩阵

> 说明：以下每一组接口均已在 `backend/docs/specs/surface-lock.json` 中验证存在且后端 Handler 已完备实现，但在当前 `frontend/apps/web/src` 中**调用数为 `0`（或对应入口页面完全缺失）**。

### 2.1 桌面端协同授权、空间修订审计与同步批次一键回滚（既有功能严重倒退）

| 能力模块 | 后端已实现路由（`surface-lock.json` 已锁定） | 当前前端状态与遗失组件 | 用户感知断层 |
|---|---|---|---|
| **桌面端浏览器 PKCE 登录授权** | `GET /api/v1/sync/auth/sessions/{sessionId}`<br>`POST /api/v1/sync/auth/sessions/{sessionId}/approve`<br>`POST /api/v1/sync/auth/sessions/{sessionId}/deny` | `/auth/desktop` 页面 `404`；前端 **0 调用** | Wails 桌面端点击登录跳浏览器直接 `404`，跨端闭环彻底中断 |
| **空间全局修订时间轴 & 桌面同步批次撤回** | `GET /api/v1/spaces/{spaceId}/revisions`<br>`GET /api/v1/spaces/{spaceId}/sync/batches`<br>`POST /api/v1/spaces/{spaceId}/sync/batches/{batchId}/rollback` | `web-features-implemented.md` 已登记的 **`ActivityDrawer` 组件彻底遗失**；前端 **0 调用** | 无法查看空间级变更历史，桌面端误同步批量文件后无法在 Web 端一键回滚批次 |
| **离线变更队列调和（Offline Reconcile）** | `POST /api/v1/spaces/{spaceId}/offline-mutations/reconcile` | `sw.ts`、`PwaInstallPrompt` 与离线队列调和器全部丢失；前端 **0 调用** | 断网重连后无法将本地积压的树结构/元数据变更与服务端冲突调和 |

### 2.2 知识库目录树编排、编辑器智能卡片、分享白名单与上下文导航

| 能力模块 | 后端已实现路由（`surface-lock.json` 已锁定） | 当前前端状态与遗失组件 | 用户感知断层 |
|---|---|---|---|
| **目录树同级手动拖拽排序** | `POST /api/v1/spaces/{spaceId}/nodes/reorder` | 侧栏树仅绑了 `moveNode`（换父节点），对 `nodes/reorder` **0 调用** | 用户无法在知识库目录树中上下拖动调整章节先后顺序 |
| **URL 智能链接卡片解析（Smart Link Unfurl）** | `POST /api/v1/unfurl` | TipTap 粘贴链接仅插入裸文本超链接，对 `/api/v1/unfurl` **0 调用** | 粘贴站内文档/多维表或外部网页链接无法转为飞书/Notion 式富媒体内联标题卡片与引用胶囊 |
| **公开/受控分享的附件精确放行白名单** | `GET /api/v1/spaces/{spaceId}/nodes/{nodeId}/share-attachments`<br>`PUT /api/v1/spaces/{spaceId}/shares/{shareId}/attachments` | 分享弹窗完全未接入附件白名单接口（**0 调用**） | 外发分享含内嵌图片/附件的文档时，无法精细勾选允许外部访客读取的附件集合，或导致分享页附件破图 |
| **Wiki 章节底部上下篇无缝阅读导览** | 基于空间树上下文计算（原 `WikiSiblingFooter`） | `WikiSiblingFooter` 在重写中遗失 | 阅读长篇制度或研发手册时，滚到底部无“上一篇 / 下一篇”连续阅读引导 |

### 2.3 个人账号治理、企业 SSO 发现、汇报线、邀请裂变与团队自助管理

| 能力模块 | 后端已实现路由（`surface-lock.json` 已锁定） | 当前前端状态与遗失组件 | 用户感知断层 |
|---|---|---|---|
| **企业 SSO 提供商动态发现与元数据** | `GET /api/v1/auth/sso/providers`<br>`GET /api/v1/auth/sso/{providerId}/metadata` | 登录页未调 `sso/providers`，也无 `/auth/sso/callback` 与错误提示 | 多 IdP 企业登录按钮图标/名称展示失准，回调异常直接白屏裸 JSON |
| **高敏操作二次提权凭证 & 邮箱 2FA 切换** | `POST /api/v1/auth/elevated-bearer`<br>`POST /api/v1/me/2fa/email` | 安全设置页漏接高敏二次验证提权令牌与邮箱双因素开关（**0 调用**） | 后端完备的 Step-up Auth 二次安全校验与邮箱 2FA 无法在个人安全中心闭环使用 |
| **账号自助申请注销（冷静期）与撤销注销** | `POST /api/v1/me/deactivation`<br>`POST /api/v1/auth/deactivation/cancel` | 个人设置无注销账号入口，登录页无冷静期内“撤销注销恢复账号”流程（**0 调用**） | 合规要求的账号自助注销与冷静期后悔恢复完全不可用 |
| **个人邀请码中心（查看配额与生成邀请）** | `GET /api/v1/me/invitations`<br>`POST /api/v1/me/invitations` | 设置弹窗与工作台均无“我的邀请码”面板（**0 调用**） | 开启邀请制注册或成员裂变邀请时，普通用户找不到生成与复制邀请链接的入口 |
| **组织架构上下级汇报线视图** | `GET /api/v1/me/reporting-line` | 个人资料卡与成员悬浮名片对 `reporting-line` **0 调用** | 后端已建模的直属上级/下级组织汇报关系在前端完全隐形 |
| **团队/部门主管自助成员管理** | `GET /api/v1/teams/{teamId}`<br>`GET /api/v1/teams/{teamId}/members`<br>`POST /api/v1/teams/{teamId}/members`<br>`DELETE /api/v1/teams/{teamId}/members/{accountId}` | `apps/web` 仅调用 `GET /api/v1/teams` 供分享选择器搜团队，**零团队详情与成员增删界面** | 部门负责人每次拉人/移人都被迫找超级管理员进独立 Console 后台代劳 |
| **我的工单反馈附件受控预览与下载** | `POST /api/v1/feedback/mine/{feedbackId}/attachments/{blobHash}/preview-session`<br>`POST /api/v1/feedback/mine/{feedbackId}/attachments/{blobHash}/download-session` | 用户端工单历史详情漏接附件预览与下载会话接口（**0 调用**） | 用户提交带截图/日志附件的反馈后，自己点开历史工单无法预览或下载附件 |

### 2.4 双轨制度空间、跨套件引用与多维表高级能力半成品缺口

除上述 **0 调用** 的彻底断联接口外，以下模块虽有基础列表请求，但交互深度远未对齐后端能力与 `2026-12-25` 总契约：
- **双轨空间检出与发布审批台**（`/api/v1/spaces/{spaceId}/publish-requests/*`、节点 `checkout` / `worm-policy`）：缺少编辑器内一键“检出到隔离协同草稿房 → 差异对比（Diff）→ 提交审批 → 审批人批注放行”的无缝引导条；
- **跨端双向反向链接网络（Backlinks）**：后端已支持节点引用关系，但云文档底部缺少 Notion 式结构化“引用本文的页面 / 多维表关联行 / 思维笔记节点”双向反链折叠面板；
- **多维表格（Bitable）**：后端 `tables-sheets` 引擎支持完整的字段类型、筛选排序分组、表单收集视图与自动化 Webhook/规则，前端目前仅暴露粗糙英文种子网格与带违禁顶栏的侧边抽屉，缺少多视图丝滑配置面板（画廊封面视图、甘特/日历时间线、字段联动配置）与一键嵌入云文档块（Synced Database View Block）。

---

## 三、管理控制台（`console/`）遗漏与失配清单

| 问题类别 | 后端路由 / 设计契约 | `console/src` 现状 | 修复要求 |
|---|---|---|---|
| **多存储引擎拓扑与驱动观测缺失** | `GET /api/v1/admin/storage/drivers`<br>`GET /api/v1/admin/storage/datastore-groups`<br>`GET /api/v1/admin/storage/blob-groups` | `console/src` **0 调用** | 在存储与基础设施页补齐多驱动能力矩阵、数据库组与冷热对象存储组拓扑状态面板 |
| **运维维护模式动作覆盖核验** | `POST /api/v1/admin/maintenance/{inspect,plan,apply,retention,verify}` | `admin-api.ts:3930` 使用动态模板 `/api/v1/admin/maintenance/${mode}`，需确保 UI 完整暴露 `inspect → plan → apply → verify` 与 `retention` 五步安全向导及干跑预览 | 补齐五态分步向导与风险确认护栏 |
| **管理员登录方式残缺（锁死风险）** | SSO / Passkey / LDAP 管理员认证 | `console/src/features/auth/sign-in.tsx` 仅支持本地密码 | 对齐 SSO、Passkey 与高敏提权登录，防止开启 `forceSsoLogin` 后锁死后台 |
| **视觉样板间化、英文硬编码与图表报错** | `dokidoki` 同源高密度管理美学 + 默认简体中文 + 零控制台报错 | 默认 `lang="en"` 深黑蓝 `shadcn-admin` 模板、每页裸露 `TanStack Router` Devtools、首页 `/` 6 条 Recharts `-1×-1` 报错、`/rbac` 裸露 `admin.diagnostics.*` 原始权限键 | 统一切入 `@kanri/design-system` 令牌与五语种 i18n（默认 `zh-Hans`），修复图表尺寸守卫，剥离生产 Devtools，补齐权限键中文语义映射 |

---

## 四、给 Antigravity（反重力）的分波次根治执行蓝图

> **执行铁律**：Antigravity 在接手本审计目录后，**严禁零敲碎打地改几个 CSS class 了事**，必须按以下 **5 个有严格先后依赖关系的波次（Wave 0 → Wave 4）** 系统性推进，且每一波次结束必须通过对应的自动化静态门禁与无头浏览器实测验收。

### Wave 0：底座止血、恢复架构门禁与 `dokidoki` 光学设计系统唯一真源（对应卷 01）
1. **架构路线收敛**：
   - 对照 `HEAD` (`f3d9a5d15`) 与 `project_plan/2026-12-25-feishu-notion-office-paradigm/01-monorepo-dokidoki-design-and-feishu-shell.md`，优先评估恢复 TanStack Start + Nitro SSR 锁定架构（或若保留当前路由宿主，必须 100% 迁回 `@kanri/design-system` + `@base-ui/react` 无框光学原语与 `packages/domains/*` 纯领域核心，**彻底清退 `apps/web/src/components/ui/*` 下 24 个越权 `shadcn/ui` (`@radix-ui/*`) 灰色边框套娃组件**）。
   - **立即恢复被删的 5 项架构静态守卫测试**（`design-system-encapsulation.test.ts`、`host-ports-isolation.test.ts`、`i18n-and-no-raw-literals.test.ts`、`optical-compositor-safety.test.ts`、`zero-top-toolbar-and-pure-blocks.test.ts`），作为 CI 与本地提交不可绕过的红线。
2. **品牌光学与多语种基线复位**：
   - 恢复 `dokidoki` 樱花粉 `#f06e8e`（`data-accent="sakura"`）与 6 套官方主题切换令牌、无 `1px` 机械灰框的三阶光学亚克力层（Surface / Floating Island / Modal Backdrop，同屏 `backdrop-filter <= 3`）及 `:lang()` 五语种 CJK 混排字偶距。
   - 同步整改 `console/`：接入同源品牌令牌、默认简体中文、剔除生产 `TanStack Router` Devtools、修复首页 6 处 Recharts 容器负宽高告警与 `/rbac` 裸权限键翻译。

### Wave 1：打通线上反向代理、Origin 准入、全渠道登录回调与 WebSocket 握手（对应卷 02）
1. 修复 `deploy/compose/docker-compose.yml`（`ADMISSION_ALLOWED_ORIGINS` 自动派生合并 `KANRI_WEB_URL` + `KANRI_CONSOLE_URL`）、`deploy/proxy/nginx.conf`（补齐 `/collab/*` 与 `/` 的 WebSocket `Upgrade`/`Connection` 及 `X-Forwarded-Proto` 透传）与独立代理 `Host`/TLS 校验。
2. 修复后端 `passkeys` 反代 HTTPS Origin 推导与 `federation` OIDC/SAML 回调错误 `302 -> /login?ssoError=...` 重定向。
3. 前端补齐 `/auth/desktop` 桌面 PKCE 授权确认页、SSO 动态提供商列表与回调错误横幅、魔法链接 `redirect` 透传；为 `AppProviders.refreshBootstrap()` 加上请求代次锁并在 `login/page.tsx` 中 `await refreshBootstrap()` 后再跳转，彻底消灭登录后弹回 `/login` 竞态与首屏 `200ms → 1800ms` 中变英闪屏。

### Wave 2：重构飞书双轨壳层、真 `Cap = 3` 引擎保活池与单一滚动几何（对应卷 03）
1. 固定 `(workspace)/layout.tsx` 组件树层级，确保 `Ctrl+B` 折叠侧栏绝不卸载 `WorkspaceTabAndSplitHost`；重写 `EngineKeepAliveHost.tsx` 实现真正的客户端 DOM 保活池（`Cap = 3` LRU 冻结/唤醒，切页耗时 `< 16ms`，连续切换 6 大套件 `data-active-engines` 真实维持 `1..3` 且 `net::ERR_ABORTED` 降为 `0`）。
2. 为工作区路由补齐即时乐观激活态与骨架边界，对目录树海量节点禁用盲目视口预取（改悬停按需预取），合并节点打开时的散装元数据请求。
3. 彻底拍平五层顶栏与三重嵌套 `overflow-y-auto`：
   - 合并壳层顶栏为单行 `44px` 极窄无框面包屑页签头（分屏自动收纳次要操作，严禁折行）；
   - 云文档移除 `CloudDocStickyBar` 顶栏，使正文首行在 `1440×900` 单栏与分屏下均落回 `y <= 240px`；
   - 全屏画布套件（Bitable / Univer / Excalidraw / MindNotes / PDF & Office 预览）一律移除 Wiki `DocumentMetadataBar` 并严格锁定 `bottom <= 900px` 零视口溢出，修复 Bitable `x = 3401px` 横向越界、页签溢出徽标常驻误报、裸 `.md`/`.ksheet` 后缀与首页 `Update` 重复文件名脏数据。

### Wave 3：兑现六大套件真 Yjs 增量协同与清零交互运行时报错（对应卷 04）
1. **云文档 & Bitable 记录侧边页**：统一共用零顶栏纯块级 TipTap v3 + Yjs `Y.XmlFragment` 内核（修复 `StarterKit` `link: false` 重复扩展警告），实装无框选区亚克力浮岛（`SelectionAcrylicIsland`）、右侧页边锚点评论轨（`MarginCommentRail`）、`EmojiKaomojiPicker`、受控空间 `draft:{nodeId}` 隔离草稿检出/发布对比条及一键沉浸演示模式（`Follow Me` 视角同步 + 激光笔）。
2. **Univer 电子表格 / Excalidraw 白板 / MindNotes 思维笔记**：移除三大套件“只读头像不绑 `Y.Doc`”的伪协同代码与 `sheet.command` 幽灵监听，全部接入真实 `Y.Doc` 增量数据结构（Univer Mutation 桥接、`Y.Map("boardElements")`、`Y.Map("mindNodes")`）；修正 `MindMapCanvas.tsx` 非法 `'bezier'` 边类型清零 41 条 React Flow 警告；修复 Univer 与 PDF 首帧 `0×0` Canvas 坍缩；将多维表与表单种子/模板库全面国际化。
3. 补齐 `public/sw-push.js`、Workbox 离线 Service Worker、`/manifest.webmanifest` 与站点图标，清零全部静态资源 `404`。

### Wave 4：按本卷差距矩阵 100% 补齐后端已实现前端未接能力
1. 恢复并升级空间 `ActivityDrawer`（对接 `spaces/{spaceId}/revisions` 与桌面同步批次 `sync/batches` + 一键 `rollback`）及离线队列 `offline-mutations/reconcile`。
2. 补齐目录树同级拖拽排序（`nodes/reorder`）、编辑器粘贴智能链接解析卡片（`POST /api/v1/unfurl` + 站内引用胶囊与底部双向反向链接面板）、分享弹窗附件放行白名单（`share-attachments`）及 `WikiSiblingFooter` 上下篇导览。
3. 在个人设置与工作台补齐：账号自助注销与冷静期恢复（`me/deactivation`）、个人邀请码中心（`me/invitations`）、直属上下级汇报线卡片（`me/reporting-line`）、高敏二次验证提权（`auth/elevated-bearer` + `me/2fa/email`）、部门主管自助团队成员管理面板（`teams/{teamId}/members`）以及个人反馈附件预览/下载会话。
4. 在 `console/` 补齐多存储驱动与存储组拓扑页（`admin/storage/{drivers,datastore-groups,blob-groups}`）、五步维护模式向导与管理员 SSO/Passkey 登录。

---

## 五、Antigravity 交付验收硬指标（Definition of Done）

每一波次合入前，必须用无头浏览器在 `1440×900`（含左右分屏 `50%/50%`）下跑通以下 **8 项硬量化门禁**：

1. **静态架构守卫全绿**：7 项 `frontend/tests/arch/*.test.ts`（含恢复的 5 项设计系统封装、零顶栏纯块级、光学合成器预算、五语种零裸字面量、端口隔离测试）100% 通过。
2. **线上反代全链路零死锁**：模拟 HTTPS 反向代理（`r.TLS == nil` + `X-Forwarded-Proto: https` + 独立公网域名 Origin）下，密码登录、SSO 回调（成功与失败回显）、Passkey 注册/断言、魔法链接、`desktop` PKCE 授权、`/collab/*` WebSocket 握手全部 `200/101`，零 `403 origin_denied`，零裸 JSON 错误页，零登录后弹回 `/login`。
3. **首屏语言与路由瞬时响应**：`zh-CN` 浏览器首次打开 `/login` 从 `0ms` 到完全水合全程保持简体中文零闪屏；连续快速点击左侧导轨与顶部多页签 10 次，URL 切换成功率 `100%`，`net::ERR_ABORTED` 数量为 **`0`**。
4. **真保活验证**：依次打开云文档、多维表格、电子表格 `3` 个套件页签后，DOM `data-active-engines === "3"`，来回切换保留选区/滚动位置且零重新挂载；按 `Ctrl+B` 折叠/展开侧栏，编辑器实例 `mountCount` 保持 **`1`**。
5. **视口几何硬红线**：`1440×900` 下云文档正文 `.ProseMirror` 起点 `y <= 240px`（分屏下同样 `y <= 260px`，严禁顶栏折行）；Bitable、Univer、Excalidraw、MindNotes、PDF/Office 预览器主容器底边严格满足 `bottom <= 900px` 且 `document.documentElement.scrollWidth <= 1440px`（零横向越界按钮，Univer 底部 Sheet 标签栏 100% 可见）。
6. **真双人 CRDT 协同验证**：启动两个独立浏览器上下文同时打开同一篇云文档、多维表记录、Univer 表格、Excalidraw 白板与思维笔记，A 端输入/拖拽后 `< 300ms` 在 B 端增量呈现，且全程零 `409 Conflict` 全量覆盖写。
7. **控制台零错误零警告**：遍历 Web 全部核心路由与 6 大套件 + Console 全部 19 个路由，`console.error` = **`0`**，React Flow / TipTap / Recharts `console.warn` = **`0`**，网络面板 `404/500` = **`0`**。
8. **前后端接口对齐度**：本卷第二节列出的全部用户工作区断联接口与第三节管理端断联接口在前端真实业务界面完成端到端闭环接线与可交互验证。
