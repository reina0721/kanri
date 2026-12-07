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
| [ISS-001](#iss-001-web-端分享链接无法生成前后端枚举契约不一致) | `P1` | `bug` / `contract` | `web`, `backend` | `open` | Web 端分享链接选择「允许在线查看与下载」或「仅登录员工可访问」时均无法生成 |
| [ISS-002](#iss-002-console-精细权限治理中心未完全接入-i18n大量暴露技术命名) | `P2` | `i18n` / `ux` | `console`, `backend` | `open` | Console 精细权限中心大量控件、12 项原子权限与内置预设暴露英文/原始技术键 |
| [ISS-003](#iss-003-web-端个人访问令牌pat权限分配直接展示原始作用域字符串) | `P2` | `i18n` / `ux` | `web` | `open` | Web 端个人访问令牌（PAT）权限勾选仅展示原始 scope 字符串，未展示人类可读说明 |
| [ISS-004](#iss-004-console-首次初始化向导密码不足-8-位时校验提示不明确) | `P3` | `ux` / `validation` | `console` | `open` | Console 首次初始化向导超级管理员步骤密码不足 8 位时误报「请先完整填写必填项」 |

---

## 待修复清单

### ISS-001 Web 端分享链接无法生成（前后端枚举契约不一致）

- **状态**：`open`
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
  - Web 前端以下位置使用了漂移的枚举值 `preview_download` 与 `authenticated`：
    - [web/src/features/shares/ShareModal.tsx](../../../web/src/features/shares/ShareModal.tsx#L28-L29)（状态类型与默认值）
    - [web/src/features/shares/ShareModal.tsx](../../../web/src/features/shares/ShareModal.tsx#L60-L66) 与 [ShareModal.tsx](../../../web/src/features/shares/ShareModal.tsx#L112-L130)（下拉选项与提交载荷）
    - [web/src/lib/api/shares.ts](../../../web/src/lib/api/shares.ts#L11-L26) 与 [web/src/lib/api/types.ts](../../../web/src/lib/api/types.ts#L259-L286)（TypeScript 接口定义）
    - [web/src/features/shares/ShareLandingPage.tsx](../../../web/src/features/shares/ShareLandingPage.tsx#L99)（落地页下载按钮条件判定）
  - 顺带问题：[ShareModal.tsx](../../../web/src/features/shares/ShareModal.tsx#L197-L199) 展示有效分享列表时直接拼接了原始英文 `{link.accessScope} · {link.viewCount ?? 0} views`，需同步接入 i18n。
- **验收标准**：
  - [ ] 统一前端分享枚举为 `preview_only` / `preview_and_download` 与 `internal` / `public`，与后端 OpenAPI 契约完全对齐。
  - [ ] 4 种「访问权限 × 访问范围」组合均可成功生成链接并在落地页正确控制预览与下载行为。
  - [ ] 有效分享列表中的访问范围与浏览次数使用当前语言文案展示。
  - [ ] 补齐 `ShareModal` 与 `ShareLandingPage` 单元测试覆盖上述 4 种组合。

---

### ISS-002 Console 精细权限治理中心未完全接入 i18n，大量暴露技术命名

- **状态**：`open`
- **级别**：`P2`（i18n 缺失 / 可用性缺陷）
- **影响端**：`console`、`backend`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在管理控制台进入「精细权限中心」（`/acl`）并选择简体中文，页面仍大面积出现中英混排和晦涩的技术标识：
    - 卡片标题显示 `添加授权/拒绝规则 & Active Rules (1)`；
    - 授权主体下拉显示 `Employee (user)`、`Team / Department (team)`、`All Employees (authenticated)`、`Select Team`；
    - 模式切换显示 `Preset` / `Custom 12 Capabilities`；备注输入框占位符为 `Note (optional)`；
    - 预设下拉显示 `online_viewer (online_viewer)`、`contributor_append (contributor_append)`、`sync_editor (sync_editor)` 等重复原始键；
    - 自定义权限区直接展示 `Allow` / `Deny (overrides Allow)` 与 12 项原始能力键（`browse`、`rename_move`、`history_view`、`sync_push`、`manage_acl` 等）；
    - 已生效规则列表展示原始 `allow`/`deny`、裸 UUID（`user: 01a25123-...`）而非员工姓名、以及原始预设键与能力键；
    - 右侧「权限生效测算器」与「权限模板工厂」「员工权限全量审计」标签页同样存在大量未翻译的英文标题、状态标识与原始能力键。
- **根因定位**：
  - [console/src/features/acl/index.tsx](../../../console/src/features/acl/index.tsx#L165)（英文 Toast）、[L258-L450](../../../console/src/features/acl/index.tsx#L258-L450)（规则表单与列表）、[L471-L545](../../../console/src/features/acl/index.tsx#L471-L545)（Explain 测算面板）、[L559-L668](../../../console/src/features/acl/index.tsx#L559-L668)（预设卡片与审计列表）以及 [L709-L746](../../../console/src/features/acl/index.tsx#L709-L746)（新建预设弹窗）直接硬编码英文文案并渲染原始枚举字符串；相较之下，Web 端已在 [web/src/locales/zh-Hans/kanri.json](../../../web/src/locales/zh-Hans/kanri.json#L204-L216) 建立了 12 项原子能力的多语种译文，而 Console 尚未补齐。
  - 后端 [backend/extensions/domains/access/acl/internal/engine/engine.go](../../../backend/extensions/domains/access/acl/internal/engine/engine.go#L259-L320) 的 `BuiltinPresets` 返回的是纯领域键（`Name: "online_viewer"`、`Description: "preset.online_viewer"`），前端直接拼接 `{p.name} ({p.key})` 导致展示重复的技术命名。
- **验收标准**：
  - [ ] Console 5 语种 locale 补齐精细权限中心全部静态文案、12 项原子能力名称与说明、7 套内置预设名称与说明、Allow/Deny 语义及 Explain 诊断面板文案。
  - [ ] 内置权限预设下拉与卡片优先展示本地化人类可读名称（自定义预设则展示用户自定义名称），不再出现 `online_viewer (online_viewer)`。
  - [ ] 已生效规则列表与 Explain 结果将 `user` / `team` 主体反查为员工姓名（邮箱）或部门名称展示，避免裸露 UUID。
  - [ ] 切换 5 种语言时 `/acl` 三个标签页均无硬编码英文与裸露技术键。

---

### ISS-003 Web 端个人访问令牌（PAT）权限分配直接展示原始作用域字符串

- **状态**：`open`
- **级别**：`P2`（i18n / 可读性缺陷）
- **影响端**：`web`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在 Web 用户端进入「个人与桌面同步设置 → 访问令牌 (PAT)」（`/settings`），权限勾选区域直接列出 `profile:read`、`spaces:read`、`files:preview`、`files:download`、`files:write`、`files:delete`、`history:restore`、`sync:pull`、`sync:push`、`acl:manage` 等 RBAC/技术作用域字符串，普通员工无法直接理解每项权限的业务含义；同时有效期天数输入框缺少字段标题与单位说明。
- **根因定位**：
  - 后端 `GET /api/v1/pats/scopes`（[backend/extensions/domains/identity/pats/internal/http/handler.go](../../extensions/domains/identity/pats/internal/http/handler.go#L301-L336) 与 [zh-Hans.json](../../extensions/domains/identity/pats/internal/locales/zh-Hans.json#L16-L26)）已按请求 `Accept-Language` 返回了完整的本地化 `description` 字段。
  - Web 前端 [web/src/features/settings/SettingsPage.tsx](../../../web/src/features/settings/SettingsPage.tsx#L311-L344) 在渲染勾选列表时完全忽略了 `sc.description`，只输出了 `<span className="font-mono">{sc.scope}</span>`；且有效期输入框（[L318-L324](../../../web/src/features/settings/SettingsPage.tsx#L318-L324)）未配 `<Label>` 与「天」单位提示。
- **验收标准**：
  - [ ] 每个 PAT 权限项展示面向普通用户的本地化名称与说明（利用后端返回的 `sc.description` 并在前端 locale 补齐简洁标题，原始 `scope` 仅作为次要辅助标识或悬停提示）。
  - [ ] 为「令牌名称」与「有效期（天）」输入框补齐清晰的字段标签。
  - [ ] 已签发令牌列表中的权限标签同步展示友好名称。

---

### ISS-004 Console 首次初始化向导密码不足 8 位时校验提示不明确

- **状态**：`open`
- **级别**：`P3`（表单校验与交互体验）
- **影响端**：`console`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在管理控制台首次初始化向导第 3 步「超级管理员」（`/setup`），用户填满所有字段但初始密码少于 8 位（例如 6 位）时，点击「下一步」弹出 `请先完整填写当前步骤的必填项`，导致用户误以为仍有空白字段未填。
- **根因定位**：
  - [console/src/features/setup/index.tsx](../../../console/src/features/setup/index.tsx#L247-L268) 中 `canProceedFromStep()` 同时校验了邮箱格式、用户名长度（`>= 2`）、密码长度（`>= 8`）与两次密码一致，但 `handleNext()` 仅单独区分了 `adminPassword !== adminPasswordConfirm`，其余校验失败一律回落到泛化提示 `setup.fillRequired`。
  - 密码输入框区域 [console/src/features/setup/index.tsx](../../../console/src/features/setup/index.tsx#L766-L789) 未展示最小长度要求（至少 8 位）的占位文案或字段说明。
- **验收标准**：
  - [ ] 密码输入框通过 placeholder 或 helper text 明确提示「至少 8 位」。
  - [ ] `handleNext()` 针对邮箱格式无效、用户名少于 2 位、密码少于 8 位、两次密码不一致、缺少 Setup Token 分别给出精确的本地化错误提示。
  - [ ] 5 语种 locale 同步新增对应校验提示文案，并补齐向导组件单元测试。
