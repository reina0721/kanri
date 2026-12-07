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
| [ISS-003](#iss-003-web-端个人访问令牌pat权限分配直接展示原始作用域字符串) | `P2` | `i18n` / `ux` | `web` | `fixed` | Web 端个人访问令牌（PAT）权限勾选仅展示原始 scope 字符串，未展示人类可读说明 |
| [ISS-004](#iss-004-console-首次初始化向导密码不足-8-位时校验提示不明确) | `P3` | `ux` / `validation` | `console` | `fixed` | Console 首次初始化向导超级管理员步骤密码不足 8 位时误报「请先完整填写必填项」 |
| [ISS-005](#iss-005-console-调用-requirebeareronly-高危运维审计接口存在鉴权断层) | `P1` | `auth` / `bug` | `console`, `backend` | `fixed` | 高危系统更新与审计接口强制 Bearer 鉴权，但默认 PAT 白名单不含 `admin:*` 导致 Console 无法签发有效令牌 |
| [ISS-006](#iss-006-console-系统更新控制面未开放后端已实现的自定义更新源与升级回滚能力) | `P1` | `feature-gap` / `ux` | `console` | `fixed` | Console 系统更新页仅展示 4 个只读字段，后端已实现的 7 个自定义源、校验、检查、预下载与升级回滚接口全部未接入 |
| [ISS-007](#iss-007-console-系统配置管理未完全开放基础设施初始化后只读运行时配置缺表单与回滚) | `P2` | `feature-gap` / `ux` | `console`, `backend` | `fixed` | 基础设施初始化后彻底只读无重配入口；运行时配置仅裸 JSON 且缺少修订历史/回滚、开关编辑与密钥状态页 |
| [ISS-008](#iss-008-console-后台-rbac-页面缺失角色权限绑定界面无法授权自定义运维角色) | `P2` | `feature-gap` / `rbac` | `console` | `fixed` | 后端与前端 API 已支持 `PUT /admin/rbac/roles/{id}/permissions`，但 RBAC 页面未提供角色勾选/绑定权限 UI |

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
