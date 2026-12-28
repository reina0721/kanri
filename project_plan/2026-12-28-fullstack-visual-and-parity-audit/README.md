# Kanri 全栈视觉走查、架构背离与前后端差距深度审计总报告（供 Antigravity 分析与执行）

[← 返回跨工作区架构演进专题索引](../README.md) · [对照 2026-12-25 现行权威总契约](../2026-12-25-feishu-notion-office-paradigm/README.md) · [对照后端已实现能力台账](../../backend/docs/plans/backend-features-implemented.md)

> **审计基准与实测环境**
> - **代码基线**：`HEAD` (`f3d9a5d15`, `v0.1.0-rc.36`) + 当前工作树未提交变更（`frontend/`、`console/`、`deploy/`、`backend/`）
> - **本地实时脚手架实测端点**：Web 工作台 `http://localhost:5273` · 管理控制台 `http://localhost:5274`（后端 API 与实时协同经 `/api/*`、`/collab/*` 反代至 `backend:30000`）
> - **实测账号与空间**：管理员 `xiaolin` / 普通受限用户 `rin`；旗舰六套件空间 `2026 研发与产品旗舰协同空间` (`01a2b3d2-b608-7964-83ae-e85c41d57040`)、WORM 制度空间 `公司管理制度与合规中心` (`01a2b3d2-b60c-70e7-a33a-e8eeddf0cda3`)、零信任受限空间 `核心架构绝密蓝图库` (`01a2b3d2-b60e-73c9-bea4-99294d97a913`)
> - **审计方法**：无头 Chrome CDP 实时渲染巡检 + DOM 几何包围盒（`getBoundingClientRect` / `getComputedStyle`）碰撞与溢出扫描 + 网络请求/Cookie/控制台异常全量抓包 + 后端 `surface-lock.json`（659 条 HTTP 路由）与前后台源码静态交叉核验

---

## 一、核心结论：为什么线上部署后“项目根本不像了、UI 破烂混乱、交互报错、回调失败、后端丰满前端贫瘠”？

通过实时浏览器视觉几何巡检与代码库逐行取证，线上部署后暴露的全面崩塌**并非零散小 Bug，而是工作树中一次偏离 `2026-12-25` 权威总契约的未提交前端重写所引发的六大系统性失格**：

1. **架构底座与视觉体系彻底背离（“项目根本不像了、没对齐飞书 × Notion × dokidoki”）**：
   - 工作树未提交变更**物理删除了 TanStack Start + Nitro SSR 全部路由及 7 项静态架构门禁中的 5 项**（`design-system-encapsulation`、`host-ports-isolation`、`i18n-and-no-raw-literals`、`optical-compositor-safety`、`zero-top-toolbar-and-pure-blocks`），擅自改写为 **Next.js 15 App Router + 24 个原装 `shadcn/ui` (`@radix-ui/*`) 模板组件**。
   - `@kanri/design-system`（`dokidoki` 樱花粉 `#f06e8e` + `@base-ui/react` 无框光学亚克力）与 14 个 `frontend/packages/domains/*` 领域包被**彻底架空**（`apps/web` 对 `@base-ui/react` 与 `@kanri/domains/*` 的实际业务引用数为 **`0`**，`--primary` 被硬编码覆盖为通用蓝 `#3370ff`，`data-accent` 为 `null`）；`console/` 则停留在深黑蓝英文 `shadcn-admin` 样板间（每页 120~448 个 `[data-slot]` 节点，甚至在生产界面底部裸露 `TanStack Router` 调试按钮）。
2. **登录回调、Cookie/Origin 准入与线上反代链路断裂（“登录回调失败”）**：
   - **桌面端 PKCE 浏览器登录回调页 `/auth/desktop` 被物理漏迁**（实测直接 `404 Not Found`）；
   - **SSO（OIDC/SAML）回调无前端承接路由**，后端 `/api/v1/auth/sso/{providerId}/callback` 遇任何状态/换票/JIT 异常直接在浏览器窗口裸吐 JSON 错误而非跳回 `/login?ssoError=...`，且登录页无任何 `ssoError` 展示逻辑；
   - **Passkey / WebAuthn 在 HTTPS 反向代理后 100% 失败**：`passkeys/internal/httpapi/handlers.go:122-132` 忽略 `X-Forwarded-Proto`，只要 `r.TLS == nil` 且未手动保存 `site.branding.publicBaseUrl`，一律按 `http://` 校验 RP Origin；
   - **线上 `docker-compose.yml` Origin 准入死锁**：`ADMISSION_ALLOWED_ORIGINS` 默认绑定 `${CORS_ALLOWED_ORIGINS:-http://localhost:5173,http://localhost:5174}` 而非跟随 `KANRI_WEB_URL`，线上未额外配 `CORS_ALLOWED_ORIGINS` 时登录、魔法链接、改密与协同 WS 全线触发 `403 origin_denied`；
   - **登录成功后 React 状态竞态弹回 `/login`**：`login/page.tsx:182-184` 在 `setSession` 尚未提交渲染前立即 `router.replace(redirectTo)`，叠加 `AppProviders.tsx` 无请求序号保护的并发 `refreshBootstrap()`，导致已签发 Cookie 却被 `WorkspaceLayout` 踢回 `/login`（实测复现）；
   - **未登录 `/login` 页 `200ms → 1800ms` 中变英闪屏**：SSR 首屏渲染简体中文，水合后因 `/api/v1/site/config` 返回 `defaultLocale: "en"` 覆盖浏览器 `zh-CN`，页面在用户眼前突变为全英文。
3. **路由点击卡死、请求风暴与伪 Keep-Alive（“连路由点击都有问题”）**：
   - 实测点击左侧导轨 `个人云盘 -> 多维表格`（`rail-nav-bases`）在两轮自动化巡检中均复现**点击后 URL 停留在原路由达 4 秒以上不跳转**。
   - 根因：全站 `src/app/(workspace)/**` **零 `loading.tsx`** + 导轨/标签栏**零乐观点击态** + Next.js RSC 导航在 HTTP/1.1 同源 6 连接池下被 1 条常驻 `/api/v1/events` SSE + 每次切页瞬发的 **12~17 条未合并 `/api/v1/*` 请求** + 全屏 `<Link>` 预取请求阻塞；一旦连续点击路由，旧请求雪崩触发 `12~17` 个 `net::ERR_ABORTED`，RSC 过渡直接丢弃。
   - `EngineKeepAliveHost.tsx` 是**彻底的“伪保活壳”**：每次路由变化调用 `budget.hibernate(prevKey)` 并直接渲染 Next.js `{children}`，实测连续打开 6 大套件时 `data-active-engines` 永远为 **`1`**，编辑器与画布每次切页均被彻底销毁重建；更致命的是 `(workspace)/layout.tsx:210-228` 在折叠侧栏（`Ctrl+B`）时切换两套不同 JSX 父节点，**按一下 `Ctrl+B` 就会把当前正在编辑的文档/表格/白板实例全部卸载销毁**。
4. **五层顶栏堆叠、三重嵌套滚动与视口裁切崩坏（“UI 破破烂烂的，UI 都乱了”）**：
   - 打开云文档时，纵向连续堆叠 `WorkspaceTabStrip (40px)` + `NodeCollaborationShell Header (107px)` + `DocumentMetadataBar (54px)` + `CloudDocStickyBar (51px)` + `PageHeaderBar (205px)`，**正文首行在 `1440×900` 屏幕上直到 `y = 457px`（屏幕下半截）才出现**；开启左右分屏后顶栏折行膨胀，**正文被挤压到 `y = 671px`，全屏仅剩底部 `229px`（25.4%）能看到文字**！
   - `NodeCollaborationShell` 不分青红皂白在电子表格、多维表、白板、思维笔记、PDF/Office 预览上方全部强塞 Wiki 专属的 `DocumentMetadataBar (54px)`，导致 Univer 电子表格（底边 `y = 1045px > 900px`，底部工作表标签栏被挤出屏幕外 + 内部 Canvas 坍缩为 `0×0` / `883×27`）、Bitable（底边 `1045px` + `新增字段` 按钮横向裸奔至 `x = 3401px`）、白板（底边 `956px`）、脑图（底边 `957px`）全部纵向溢出视口。
   - `SplitWorkspaceContainer`、`WorkspaceLayout <main>` 与 `NodeCollaborationShell` 形成**三层嵌套 `overflow-y-auto`**，导致滚动时两个 `sticky top-0` 顶栏失灵滑出视口（`y = -220px` / `-59px`）或透明叠字；`WorkspaceTabStrip` 溢出下拉按钮无论是否溢出永远显示页签总数徽标；多处裸露 `.md`/`.ksheet`/`.kbase` 文件后缀、小写内部枚举徽标（`doc`/`bitable`/`sheet`/`office-word`）及首页动态流 `Update xxx.ksheet xxx.ksheet` 重复脏字符串。
5. **六大套件“伪实时协同”与高频交互运行时报错（“点击交互一堆错误”）**：
   - **三大套件“假装接入 Yjs”**：`BitableWorkspaceView.tsx`、`UniverSheetCanvas.tsx`、`MindNotesStudioView.tsx` 均实例化了 `new KanriYjsProvider({ mode: 'code' })`，但**仅拿来渲染顶栏“实时在线头像”，完全未绑定 `Y.Doc` 数据同步**，底层仍是整文件 JSON `PUT .../content` 覆盖写（多人同编必弹 `409 Conflict` 或静默丢数据）；`UniverSheetCanvas.tsx:595` 甚至监听了一个全仓没有任何前后端代码发送过的幽灵事件 `msg.type === 'sheet.command'`；`ExcalidrawCanvas.tsx` 完全无 Yjs；`CloudDocEditorView.tsx` 默认退回手动点“保存”的 `.md` 模式，且保留了总契约明令禁止的顶栏 `可视化 | 分屏 | Markdown` 切换条。
   - **实测控制台与交互报错**：打开思维笔记瞬间狂刷 **41 条 React Flow 警告**（`@xyflow/react` v12 不存在 `"bezier"` 边类型 + 非法隐藏归属角标）；打开多维表格刷 `[tiptap warn]: Duplicate extension names found: ['link']`；打开管理控制台首页刷 **6 条 Recharts `width(-1) and height(-1)` 图表容器坍缩警告**；点击浏览器推送因 `/sw-push.js` 返回 `404 text/html` 直接失败；`/manifest.webmanifest` 与 `/favicon.ico` 全线 `404`。
6. **后端 659 个已实现接口 vs 前端大面积断联与既有功能倒退（“后端实现了好多，前端少得可怜”）**：
   - 经对 `backend/docs/specs/surface-lock.json` 全部 **659** 条后端 HTTP 路由的静态交叉扫描：**多达 64 条面向用户/工作区的后端已实现路由在 `frontend/apps/web/src` 中零接入**，8 条管理端路由在 `console/src` 中零接入（或路径拼接不匹配），且 `web-features-implemented.md` 明确登记过的空间动态与桌面同步批次撤回抽屉（`ActivityDrawer`）、桌面端 PKCE 授权页、自助账号注销与撤销、个人邀请码中心、汇报线查询、部门主管自助管成员、目录树手动拖拽排序（`nodes/reorder`）、智能链接卡片（`/api/v1/unfurl`）、反馈附件预览/下载、分享附件白名单、PWA 离线缓存与上下篇导航（`WikiSiblingFooter`）全部在重写中遗失。

---

## 二、分卷审计报告导航（按根因域拆分，供 Antigravity 逐卷消费）

| 卷号 | 报告文件 | 覆盖问题域与核心交付 | 最高严重度 |
|---|---|---|---|
| **卷 01** | [`01-architecture-betrayal-and-design-system-collapse.md`](01-architecture-betrayal-and-design-system-collapse.md) | 未提交 Next.js/shadcn 重写取证、5 项被删架构守卫清单、`@kanri/design-system` (`dokidoki` 光学亚克力) 与 14 个 `packages/domains/*` 架空分析、Console 样板间化与双窗桌面端断层 | **P0 · 架构失格** |
| **卷 02** | [`02-auth-login-callback-and-online-deployment-failures.md`](02-auth-login-callback-and-online-deployment-failures.md) | 7 条登录与回调失败根因链：SSO 回调裸 JSON 与缺页、Passkey 反代 `http` Origin 误判、`/auth/desktop` 404、登录后竞态弹回 `/login`、`docker-compose` `ADMISSION_ALLOWED_ORIGINS` 死锁、生产 Nginx `/collab` WS 断流与 Node 代理 `Host`/TLS 漏洞、`/login` 中变英闪屏 | **P0 · 线上阻断** |
| **卷 03** | [`03-routing-keepalive-scroll-and-visual-ui-defects.md`](03-routing-keepalive-scroll-and-visual-ui-defects.md) | 导轨路由点击卡死与 12~17 次 `ERR_ABORTED` 请求风暴根因、`EngineKeepAliveHost` 伪保活与 `Ctrl+B` 毁灭性重挂载、五层顶栏挤压（分屏仅剩 25.4% 正文区）、三重嵌套滚动与粘性顶栏失效、视口溢出与脏文案/裸枚举实测坐标台账 | **P0 · 交互与布局崩坏** |
| **卷 04** | [`04-six-suites-interaction-and-fake-crdt-audit.md`](04-six-suites-interaction-and-fake-crdt-audit.md) | 六大套件（云文档、多维表格、Univer 表格、独立表单、Excalidraw 白板、思维笔记）与四类受控预览器的“伪 Yjs 协同”取证、41 条 React Flow 报错、TipTap 重复扩展、双轨治理缺失及 PWA/推送 404 诊断 | **P1 · 核心套件失真** |
| **卷 05** | [`05-backend-to-frontend-parity-matrix-and-antigravity-plan.md`](05-backend-to-frontend-parity-matrix-and-antigravity-plan.md) | 后端 659 路由 vs Web/Console 逐项未接入矩阵（64 + 8 条精确路由）、既有已实现功能遗失清单，以及面向 **Antigravity（反重力）** 的分波次根治架构方案与自动化验收门禁 | **P0~P1 · 全量补齐蓝图** |

---

## 三、给 Antigravity（反重力）的首要决策提醒

在开始写代码修补前，必须先按 **卷 01** 与 **卷 05 第一节** 做出明确且彻底的底座收敛，**严禁在当前千疮百孔的 `apps/web` 上继续打表面 CSS 创可贴**：

1. **优先恢复静态架构门禁与 `dokidoki` 光学设计系统唯一真源**：将 `@kanri/design-system`（樱花粉 `#f06e8e` + `@base-ui/react` 无框光学亚克力 + 五语种 `:lang()` CJK 排版）真正贯穿应用壳层与组件原语，清退越权混入的 `shadcn/ui` 灰色边框卡片套娃，恢复被删的 5 项 `frontend/tests/arch/*.test.ts` 守卫。
2. **一次性打通线上反向代理、Origin 准入、SSO/Passkey/Desktop 回调与 `/collab` WebSocket 全链路**（卷 02），确保任何公网域名 + HTTPS 反代拓扑开箱零死锁。
3. **重构单一滚动主舞台 + 真 DOM 级 `Cap = 3` 引擎保活池 + 零顶栏沉浸套件舞台**（卷 03、卷 04），把被五层顶栏吃掉的 `50%~75%` 纵向屏幕还给内容创作者，并将三大套件的“假 Yjs 在线头像”替换为真实的增量 CRDT 协同。
4. **按卷 05 的 64+8 接口差距矩阵逐项把后端已经写好的硬核能力补齐到前端与控制台**，跑通无头浏览器全链路视觉与交互回归验证。
