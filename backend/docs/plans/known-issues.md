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
| [ISS-009](#iss-009-web-端-muted-主题令牌语义冲突导致全局多处渲染浅黑色块) | `P2` | `ui` / `theme` | `web` | `open` | Web 端 `--muted` 被设为文字深灰色而组件按 shadcn 约定混用 `bg-muted` 与 `text-muted-foreground`，导致顶部 `Ctrl K`、搜索筛选悬停等 33 个文件 78 处出现同色浅黑色块 |
| [ISS-010](#iss-010-web-端个人访问令牌权限文案未生效并展示语言代码) | `P2` | `i18n` / `bug` | `web`, `backend` | `open` | PAT 权限卡片仍显示原始 `profile:read` 且说明显示字面量 `zh-Hans`（`i18next` 冒号命名空间截断 + 后端 `Catalog.Render` 返回值顺序写反） |
| [ISS-011](#iss-011-邮箱两步验证跳过发信校验与确认直接开启且无法关闭) | `P0` | `security` / `bug` / `contract` | `web`, `backend`, `console` | `open` | 未配置邮件服务且无验证码确认流程即可一键开启邮箱 2FA，开启后因无邮件通道与关闭接口 `purpose` 契约漂移导致彻底无法关闭甚至锁死账号 |
| [ISS-012](#iss-012-web-与-console-存在缺失-i18n-键及残留硬编码文案) | `P2` | `i18n` / `ux` | `web`, `console` | `open` | Web 空间切换器直接裸露 `nav.workbench` 缺失键；日/韩语局部未译、Console 登录页存在硬编码 `2FA Code`，且缺少 i18n 漏键自动守卫 |
| [ISS-013](#iss-013-站点品牌与公开运行时配置契约失配导致前端未生效) | `P1` | `contract` / `bug` / `ux` | `web`, `console`, `backend` | `open` | Setup 与 `site.branding` 配置的产品名等站点信息在前端完全不生效：后端 `GET /api/v1/site/config` 与 Web `PublicSiteConfig` 存在大面积结构与字段名失配，Console 亦未消费站点品牌配置 |

---

## 待修复清单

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
  - [ ] 补齐自定义角色分配 `admin.system_update.manage` 后在系统更新页生效的端到端验收测试（待启动含 MongoDB 8.0 副本集或嵌入式集成环境后执行浏览器 E2E 验证）。

---

### ISS-009 Web 端 muted 主题令牌语义冲突导致全局多处渲染浅黑色块

- **状态**：`open`
- **级别**：`P2`（全局 UI 视觉污染 / 文字不可读）
- **影响端**：`web`
- **提出日期**：2026-12-09
- **复现现象**：
  - Web 客户端顶部「快速搜索...」按钮右侧本应展示快捷键徽标 `Ctrl K`（`<kbd>`），实际渲染为一块深灰/浅黑色块，文字完全不可见。
  - 点击打开「快速搜索」弹窗（`CommandPalette`），顶部筛选栏底色偏暗；鼠标悬停在「仅文件」「仅文件夹」等按钮时，按钮直接变为深灰/浅黑色块并吞没按钮文字。
- **根因定位**：
  - [web/src/index.css](../../../web/src/index.css#L74-L76) 将 Tailwind v4 工具类 `--color-muted` 映射到 `--muted`，而 [web/src/index.css](../../../web/src/index.css#L157-L161)（浅色主题）与 [web/src/index.css](../../../web/src/index.css#L237-L240)（深色主题）把 `--muted` 定义为与 `--muted-foreground` 完全相同的**文字/图标色**（浅色均为 `215 16% 47%`，深色均为 `220 10% 60%`），另设非标准变量 `--muted-surface`（`210 40% 96%` / `222 16% 18%`）作为浅底色。
  - 然而 Web 端大量组件按标准 shadcn/ui 约定组合使用 `bg-muted` / `hover:bg-muted` / `bg-muted/*` 与 `text-muted-foreground`：
    - 顶部快捷键徽标：[web/src/layout/AppLayout.tsx](../../../web/src/layout/AppLayout.tsx#L236-L238)（`bg-muted ... text-muted-foreground` 渲染 `Ctrl K`）；
    - 搜索弹窗筛选条与悬停态：[web/src/features/search/CommandPalette.tsx](../../../web/src/features/search/CommandPalette.tsx#L138-L171)（`bg-muted/30` 与 `text-muted-foreground hover:bg-muted`）。
    - 因前景色与背景色 HSL 值 100% 相同，文字在背景上彻底隐身，视觉上表现为「浅黑色块」。
  - **全仓污染审计**：
    - `bg-muted` / `hover:bg-muted` / `bg-muted/*` 在 `web/src` 中共污染 **33 个文件、78 处**，波及核心 shadcn 组件（`avatar.tsx`、`dropdown-menu.tsx`、`select.tsx`、`sonner.tsx`、`tabs.tsx`）以及 `AppLayout.tsx`、`CommandPalette.tsx`、`AclDrawer.tsx`（8 处）、`FolderView.tsx`（8 处）、`SettingsPage.tsx`（6 处）、`SearchPanel.tsx`（5 处）、`TreePanel.tsx`（4 处）、`DocumentView.tsx`、`DiffViewer.tsx`、`HistoryDrawer.tsx`、`ConflictMergeModal.tsx`、`ShareModal.tsx`、`ShareLandingPage.tsx`、`StepUpDialog.tsx`、`LoginForm.tsx` 等。
    - 反向审计：`text-muted` / `border-muted`（不含 `-foreground`）仅出现在 [web/src/index.css](../../../web/src/index.css) 内部（42 处），无任何 `.tsx` 文件依赖该非标准用法。
- **验收标准**：
  - [ ] 将 [web/src/index.css](../../../web/src/index.css) 内部全部 42 处旧式 `text-muted` / `border-muted` 迁移为标准 `text-muted-foreground` / `border-border`，并将 `--muted` 恢复为标准 shadcn 表面色（浅色 `210 40% 96%`、深色 `222 16% 18%`），与 `--muted-surface` 语义统一。
  - [ ] 核查全部 33 个涉及 `bg-muted` 的文件在浅色/深色主题下的静态与悬停对比度，确认顶部 `Ctrl K` 徽标、搜索弹窗筛选条及按钮悬停态、标签、骨架/占位底色等均清晰可读。
  - [ ] 新增主题令牌对比度单元测试，断言浅色与深色模式下 `--muted` 与 `--muted-foreground` 亮度差满足可读性阈值，防止同类令牌语义污染回归。

---

### ISS-010 Web 端个人访问令牌权限文案未生效并展示语言代码

- **状态**：`open`
- **级别**：`P2`（i18n 失效 / 前后端双根因缺陷）
- **影响端**：`web`、`backend`
- **提出日期**：2026-12-09
- **复现现象**：
  - 在 Web 客户端进入「个人与桌面同步设置 → 访问令牌」（`/settings`），虽然 [ISS-003](#iss-003-web-端个人访问令牌pat权限分配直接展示原始作用域字符串) 已补充表单标题与 5 语种译文，但 10 项权限卡片的主标题仍全部显示原始技术键（`profile:read`、`spaces:read`、`files:preview` 等），且每张卡片下方的说明文案全部错误显示为字面量语言代码 `zh-Hans`。
  - 另查：右上角用户菜单文案为「个人与同步设置」，而设置页主标题为「个人与桌面同步设置」，Tab 名称为「访问令牌」，需顺带核对命名一致性与 5 语种覆盖。
- **根因定位**：
  - **前端根因（`i18next` 冒号命名空间截断）**：[web/src/lib/i18n.ts](../../../web/src/lib/i18n.ts#L59-L67) 初始化 `i18next` 时未设置 `nsSeparator: false`（默认以 `:` 区分 namespace 与 key）。[web/src/features/settings/SettingsPage.tsx](../../../web/src/features/settings/SettingsPage.tsx#L780-L782) 与 [web/src/features/settings/SettingsPage.tsx](../../../web/src/features/settings/SettingsPage.tsx#L872) 拼接 `t('settings.patScopes.' + sc.scope)` 时，`sc.scope` 含冒号（如 `profile:read`），被 `i18next` 误解析为命名空间 `settings.patScopes.profile` 下的键 `read`，导致全部 10 项查词失败并回落到 `defaultValue: sc.scope`。经全仓检查，这 10 个 `settings.patScopes.*` 是 Web locale 中唯一含冒号的键。
  - **后端根因（`Catalog.Render` 返回值顺序写反）**：[backend/contracts/expression/catalog.go](../../contracts/expression/catalog.go#L74-L94) 中 `(*Catalog).Render(...)` 的返回签名为 `(locale string, text string)`；但 [backend/extensions/domains/identity/pats/internal/http/handler.go](../../extensions/domains/identity/pats/internal/http/handler.go#L311-L324) 第 317 行写成了 `desc, _ := locales.Catalog().Render(accepted, scopeDescriptionKey(sc), nil)`，误将第 1 个返回值（命中语言代码 `"zh-Hans"`）赋给了 `Description`，把真正的本地化说明丢弃到了 `_`。（全仓排查其余 4 处 `Catalog().Render` 调用均已正确接收为 `loc, msg` / `_, desc`，仅 `pats` 这一处写反。）
- **验收标准**：
  - [ ] 后端修正 [backend/extensions/domains/identity/pats/internal/http/handler.go](../../extensions/domains/identity/pats/internal/http/handler.go#L317) 为 `_, desc := locales.Catalog().Render(...)`，并补齐 `GET /api/v1/pats/scopes` 单元测试断言 `description` 为真实多语种说明而非语言代码（禁止等于 `en` / `zh-Hans` 等 locale 标识）。
  - [ ] Web 前端将 PAT scope 键名规范化（例如将 `:` 替换为 `_` 或显式传 `nsSeparator: false`），确保权限选择卡片与已签发令牌列表在 5 语种下均正确显示人类可读名称 + 后端说明，原始 `scope` 仅作为辅助标识。
  - [ ] 统一用户菜单、页面主标题与 Tab 标题在 5 语种中的称谓，并补齐 `SettingsPage` PAT 权限渲染单元测试。

---

### ISS-011 邮箱两步验证跳过发信校验与确认直接开启且无法关闭

- **状态**：`open`
- **级别**：`P0`（安全控制失效 / 账号锁死风险）
- **影响端**：`web`、`backend`、`console`
- **提出日期**：2026-12-09
- **复现现象**：
  - 在全新部署、后台 Console 尚未配置任何 SMTP / 邮件发送服务的 Kanri 实例中，进入 Web 端「个人与桌面同步设置 → 账号安全 → 两步验证 (2FA)」，页面直接展示可点击的「开启邮箱两步验证」按钮。
  - 点击「开启邮箱两步验证」后，无密码确认、无发送验证码验证邮箱可达性步骤，瞬间弹窗提示「已开启邮箱验证码两步验证」并直接生效。
  - 开启后用户尝试点击「关闭两步验证」：系统强制要求输入密码与邮箱验证码，但后台根本没有配置邮件通道，无法发出任何邮件；即便管理员后续配置了 SMTP，点击「发送邮箱验证码」也会被后端直接拒绝，导致用户完全无法关闭邮箱两步验证，退出登录后账号将彻底锁死。
- **根因定位**：
  - **1. 开启流程缺失两阶段验证码确认与密码复核**：[web/src/features/settings/SettingsPage.tsx](../../../web/src/features/settings/SettingsPage.tsx#L229-L241) 直接调用 `POST /api/v1/me/2fa/email`；后端 [backend/extensions/domains/identity/verification/internal/devices/provision.go](../../extensions/domains/identity/verification/internal/devices/provision.go#L90-L106) 对 `isTOTP=false` 未像 TOTP 那样走「发起待验证 → 校验收到的 6 位邮箱验证码 → 正式生效」两阶段确认，只要账号有邮箱字段便立即调用 `EnableEmail` 落库生效。
  - **2. 未校验系统邮件通道（`mail.delivery`）是否已配置与启用**：
    - 后端运行时配置 `mail.delivery`（[backend/extensions/domains/site/runtimeconfig/api/runtimeconfig.go](../../extensions/domains/site/runtimeconfig/api/runtimeconfig.go#L341-L348)）默认 `Enabled: false` 且 `Host` / `Username` / `Password` / `FromAddress` 均为空；[backend/extensions/integrations/maildelivery/internal/delivery/send.go](../../extensions/integrations/maildelivery/internal/delivery/send.go#L98-L135) 实际发信时会返回 `mail delivery is disabled by runtime configuration` 或 `SMTP configuration is incomplete`。
    - 后端 `CreateFactor` 未检查发信能力是否就绪；公开站点配置 `GET /api/v1/site/config`（[backend/extensions/domains/site/runtimeconfig/internal/http/handler.go](../../extensions/domains/site/runtimeconfig/internal/http/handler.go#L693-L754)）也未向前端暴露邮件服务可用性（如 `auth.emailDeliveryAvailable` / `mail.enabled`），且 `allowMagicLinkLogin` 在未配置邮件时默认返回 `true`（`L747`）。
    - Web 前端 [web/src/features/settings/SettingsPage.tsx](../../../web/src/features/settings/SettingsPage.tsx#L557-L567) 未根据邮件通道就绪状态禁用或隐藏「开启邮箱两步验证」入口。
  - **3. 关闭流程存在前后端 `purpose` 契约漂移（即使配好 SMTP 也必败）**：
    - 关闭接口 [backend/extensions/domains/identity/verification/internal/devices/recovery.go](../../extensions/domains/identity/verification/internal/devices/recovery.go#L131-L136) 强校验 purpose 为 `"delete-email-2fa"` 的邮箱验证码；
    - 后端发信接口 [backend/extensions/domains/identity/verification/internal/email/send.go](../../extensions/domains/identity/verification/internal/email/send.go#L60-L64) 白名单仅接受 `"delete-email-2fa"` 或 `"disable-email-2fa"`；
    - Web 前端 [web/src/features/settings/SettingsPage.tsx](../../../web/src/features/settings/SettingsPage.tsx#L243-L250) 调用 `authAPI.sendMy2FAEmailCode('disable_2fa')`（使用下划线），必然触发后端 `InvalidSend` 拒绝，导致无论是否配置 SMTP 都无法发出关闭验证码。
  - **4. 缺失管理员紧急重置 2FA 兜底能力**：后台未提供超级管理员为被锁死员工紧急解绑 2FA 的接口与 Console 入口，一旦邮件服务异常或设备丢失无法自救。
- **验收标准**：
  - [ ] **邮件服务前置门禁**：后端通过统一能力探针/配置判定（`mail.delivery` 启用且 SMTP 配置完整，或环境变量 SMTP 完整）判断发信可用性；在 `GET /api/v1/site/config` 暴露 `mailDeliveryEnabled`（未配置邮件时同步将 `allowMagicLinkLogin` 视为不可用）。
  - [ ] **开启邮箱 2FA 两阶段闭环**：后端改造邮箱 2FA 开启流程为「输入当前密码 + 向绑定邮箱发送真实确认验证码 → 用户回填验证码校验通过后才正式写入启用」，并新增对应邮件模板与 `enable-email-2fa` purpose；若邮件服务未配置或发送失败，后端直接返回结构化错误（如 `verification.mail_not_configured` / `503`），绝不允许开启。
  - [ ] **Web 端前置禁用与引导**：当 `siteConfig` 指示邮件服务未就绪时，Web 端「开启邮箱两步验证」按钮置灰并给出清晰本地化提示（需管理员在控制台配置邮件服务），避免误导普通用户。
  - [ ] **修复关闭 2FA 契约漂移**：将 [web/src/features/settings/SettingsPage.tsx](../../../web/src/features/settings/SettingsPage.tsx#L245) 的 `'disable_2fa'` 修正为后端规范值 `'delete-email-2fa'`，确保可正常发信并关闭邮箱 2FA。
  - [ ] **管理员紧急重置与 SMTP 配置引导**：评估在 Console 员工管理页提供受 `RequireBearerOnly` 与审计保护的「紧急重置 2FA」能力，并在 Console 系统配置中突出 `mail.delivery` 配置与测试发信入口。
  - [ ] 补齐前后端单元与边界测试：未配置 SMTP 时开启邮箱 2FA 必被拒绝、配置 SMTP 后须先验证真实邮箱验证码方可生效、关闭流程使用 `'delete-email-2fa'` 可完整闭环。

---

### ISS-012 Web 与 Console 存在缺失 i18n 键及残留硬编码文案

- **状态**：`open`
- **级别**：`P2`（i18n 缺失 / 展示缺陷）
- **影响端**：`web`、`console`
- **提出日期**：2026-12-09
- **复现现象**：
  - 在 Web 客户端点击左侧「切换资料空间」下拉菜单，首项入口直接显示原始键名 `nav.workbench` 而非本地化文案「工作台」。
  - 切换日语 / 韩语或触发管理控制台登录二次验证时，仍存在局部未翻译英文与硬编码文案。
- **根因定位**：
  - [web/src/features/sidebar/SpaceSwitcher.tsx](../../../web/src/features/sidebar/SpaceSwitcher.tsx#L107) 调用 `t('nav.workbench')`，但 5 语种 `web/src/locales/{en,zh-Hans,zh-Hant,ja,ko}/kanri.json` 均未定义 `nav.workbench`（同为跳转工作台的 [web/src/components/UserMenu.tsx](../../../web/src/components/UserMenu.tsx#L79) 使用的是已有键 `workbench.home`）。
  - 全仓 5 语种扫描检出的其余未译与硬编码残留：
    - Web `ja/kanri.json` 与 `ko/kanri.json` 中 `viewer.versionTag` 仍为英文原文；
    - Console `ja.json` 与 `ko.json` 中 `dashboard.liveness`、`dashboard.readiness` 仍为英文原文；
    - Console 登录页 [console/src/features/auth/sign-in.tsx](../../../console/src/features/auth/sign-in.tsx#L120) 硬编码 `<Label htmlFor='admin-totp'>2FA Code</Label>`，未接入 `t()`。
  - Web 与 Console 均缺少自动化 i18n 静态守卫测试（校验代码中全部静态 `t()` 调用键在 5 语种 locale 中存在），导致漏键在构建与单测中静默逃逸。
- **验收标准**：
  - [ ] 补齐 `nav.workbench`（或统一复用 `workbench.home` 并同步 5 语种 `kanri.json`），消除空间切换器裸露键名。
  - [ ] 补齐 Web `ja` / `ko` 的 `viewer.versionTag`、Console `ja` / `ko` 的 `dashboard.liveness` / `dashboard.readiness` 以及 Console 登录页 `2FA Code` 的 5 语种本地化。
  - [ ] 为 Web 与 Console 分别新增 i18n 键存在性与 5 语种完整性单测守卫，后续任何 `t('...')` 缺失键或跨语种漏键均在测试阶段直接拦截。

---

### ISS-013 站点品牌与公开运行时配置契约失配导致前端未生效

- **状态**：`open`
- **级别**：`P1`（前后端契约大面积失配 / 站点配置失效）
- **影响端**：`web`、`console`、`backend`
- **提出日期**：2026-12-09
- **复现现象**：
  - 管理员在首次初始化向导（`/setup` 或 `/bootstrap`）或后台运行时配置（`site.branding`）中修改了产品名（`siteName`）、标语、Logo、页脚、密码策略、上传/PAT 限制或功能开关，但 Web 客户端顶栏、登录页、分享页、浏览器标签标题仍始终显示默认 `Kanri`，管理控制台（Console）也完全无视已配置的产品名与品牌信息。
- **根因定位**：
  - **1. 后端 `GET /api/v1/site/config` 与 Web `PublicSiteConfig` 契约大面积漂移（6/8 个区块失配）**：
    - 后端 [backend/extensions/domains/site/runtimeconfig/internal/http/handler.go](../../extensions/domains/site/runtimeconfig/internal/http/handler.go#L139-L155) 与 [L720-L783](../../extensions/domains/site/runtimeconfig/internal/http/handler.go#L720-L783) 返回的 `siteConfigDTO` 与 Web [web/src/lib/api/siteConfig.ts](../../../web/src/lib/api/siteConfig.ts#L74-L86) 及 [web/src/lib/api/types.ts](../../../web/src/lib/api/types.ts#L87-L165) 存在严重结构与命名不一致：
      - **品牌区（`site.branding`）**：后端返回平铺顶层字段 `siteName`、`siteTagline`、`logoUrl`、`faviconUrl`、`publicBaseUrl`、`defaultLocale`、`customFooterText`、`supportEmail`；Web 却只读取嵌套对象 `raw?.branding`（永远为 `undefined`），且把 `siteTagline` 写成 `tagline`，导致全部品牌配置被静默丢弃并回落默认值 `'Kanri'`。另 Web [AppLayout.tsx](../../../web/src/layout/AppLayout.tsx#L167-L171) 消费的 `announcementEnabled` / `announcementText` 在后端 `site.branding` Schema（[schemas.go](../../extensions/domains/site/runtimeconfig/internal/schemas/schemas.go#L163-L179)）中尚未定义。
      - **认证策略（`auth`）**：后端返回 `passwordMinLength` / `passwordRequireUppercase` / `passwordRequireDigit` / `passwordRequireSymbol` / `requireMfaForAllUsers`，Web 读取 `minPasswordLength` / `requireUppercase` / `requireNumber` / `requireSymbol` / `require2FAForAll`（6 项中 5 项失配）。
      - **存储配额（`storage`）**：后端返回 `globalMaxFileBytes`，Web 读取 `maxFileSizeBytes`。
      - **访问令牌（`pats`）**：后端返回 `maxTokensPerUser` / `maxExpiryDays`，Web 读取 `maxPerUser` / `maxTtlDays` / `defaultTtlDays`。
      - **预览水印（`preview`）**：后端返回 `watermarkRotation` / `watermarkEnabled` / `maxPages`，Web 读取 `watermarkRotationDeg` / `officeConvertEnabled` / `thumbnailMaxWidthPx`。
      - **功能模块（`features`）**：后端返回 `fulltextSearchEnabled` / `commentsEnabled` / `approvalsEnabled` / `locksEnabled` / `collabEnabled` / `notificationsEnabled`，Web 读取 `fullTextSearch` / `comments` / `approvals` / `realtimeCollab` / `notifications`（全 5 项失配，恒为 `false`）。
  - **2. Console 未消费 `GET /api/v1/site/config` 站点品牌配置**：
    - Console 侧边栏 [console/src/components/layout/app-sidebar.tsx](../../../console/src/components/layout/app-sidebar.tsx#L37-L40)、登录页 [console/src/features/auth/sign-in.tsx](../../../console/src/features/auth/sign-in.tsx#L90-L91) 与静态标题 [console/index.html](../../../console/index.html#L6) 均仅展示本地静态文案 `t('brand')`（`"Kanri"`），从未加载并应用后端 `site.branding` 的产品名、Logo 与 Favicon。
  - **3. 初始化写入静默吞错与未完全落地的品牌项**：
    - [console/src/features/setup/index.tsx](../../../console/src/features/setup/index.tsx#L606-L622) 在完成 Setup 后异步写入 `site.branding` 时以空 `catch {}` 静默吞错，若写入失败管理员无任何感知；
    - 后端返回的 `customFooterText`、`supportEmail` 与 `defaultLocale` 在 Web / Console 端尚未完整应用（如首次访问无本地语言偏好时采用站点 `defaultLocale`，以及页脚/支持邮箱展示）。
- **验收标准**：
  - [ ] 以后端 `GET /api/v1/site/config` OpenAPI 契约为唯一事实源，统一对齐 `site.branding`（含是否补充站点公告字段）、`auth`、`storage`、`pats`、`preview`、`realtime`、`features` 全部字段结构与映射，消除静默丢字段问题。
  - [ ] Web 端正确应用动态 `siteName`、`siteTagline`、`logoUrl`、`faviconUrl`、`customFooterText`、`supportEmail`、`defaultLocale` 以及密码策略、PAT 限额与功能开关，覆盖顶栏、登录页、分享落地页与 `document.title`。
  - [ ] Console 端启动时加载 `GET /api/v1/site/config`（并在后台修改 `site.branding` 后自动刷新缓存），使侧边栏品牌名/Logo、登录页与 `document.title` 同步展示已配置的产品名。
  - [ ] Setup 向导写入 `site.branding` 失败时显式给出非阻断告警提示，不再空 `catch` 静默吞错。
  - [ ] 补齐前后端契约一致性单元测试（使用后端真实 `siteConfigDTO` JSON 样例校验 Web 与 Console 解析结果，禁止再出现字段漂移）。
