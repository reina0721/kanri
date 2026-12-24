# console/AGENTS.md — Kanri Management Console Workspace Guide

本文件说明 `console/` 管理控制台工作区（面向组织生命周期、三平面权限 `Teams × RBAC × ACL`、内容合规 DLP/SIEM 及 `/storage` 异构多存储拓扑编排的高密度治理工作台）的架构边界、设计系统原则与验证入口。顶层思考与团队主创心性遵循 [`autonomous-thinking-and-breakthrough`](../.agents/skills/autonomous-thinking-and-breakthrough/SKILL.md) 与 [`creator-craft-ethos`](../.agents/skills/creator-craft-ethos/SKILL.md)。

> **本工作区挂载的架构与交互认知组合**：在 `console/` 设计、重构或审视治理工作台页面时，协同运用 [`master-design-karri-jobs`](../.agents/skills/master-design-karri-jobs/SKILL.md)（高密度低噪效率工作台、键盘流与状态清晰度）、[`frontend-system-composition`](../.agents/skills/frontend-system-composition/SKILL.md)、[`master-craft-rauno-emil`](../.agents/skills/master-craft-rauno-emil/SKILL.md)、[`frontend-design-mindset`](../.agents/skills/frontend-design-mindset/SKILL.md)、[`master-web-roe-harris`](../.agents/skills/master-web-roe-harris/SKILL.md)、[`master-react-abramov-vercel`](../.agents/skills/master-react-abramov-vercel/SKILL.md) 与 [`master-monolith-dhh-linsley`](../.agents/skills/master-monolith-dhh-linsley/SKILL.md)。
> **专职定位与工作台气质**：`console/` 服务于高频审阅、拓扑热切与安全审计，优先采用克制无噪的表面明度阶梯、等宽数字对齐（`tabular-nums`）、URL 可分享筛选/分页状态与确定性的高危操作防呆，不混入面向内容展陈的装饰性氛围色雾。

## 一、工作区核心边界与因果约定

1. **OpenAPI 编译期强类型派生与业务域解耦**：
   - 后端管理接口契约统一从 `src/lib/api-generated.d.ts`（`components['schemas']` 与 `paths`）编译期派生，逐步拆解并清退 `src/lib/admin-api.ts` 中的手写影子接口，根治跨端字段漂移；
   - 各治理业务域（用户与离职交接、组织架构树、空间与孤儿治理、ACL 中心与 Explain 诊断图、RBAC 模板、DLP 与隔离区、存储拓扑与在线迁移 `/storage`、审计哈希链与系统自更新）按单向边界内聚拆分，避免将列表筛选、详情抽屉、批量弹窗与传输映射堆进单一百 KB 级组件文件；工作区架构文档索引见 [`docs/README.md`](docs/README.md)。
2. **高敏 Step-Up 提权隔离、URL 状态真源与十万级承载**：
   - `RequireBearerOnly` 高敏管理动作（存储热切与数据迁移、密钥轮换、全局会话吊销、审计链导出、员工硬删除）的二次提权令牌与常规登录会话严格解耦：提权令牌过期或 `401` 时仅触发原位 Step-Up 提权续接，不误踢管理员整站会话；
   - 所有管理表格的搜索词、筛选条件、排序列与远程分页游标双向同步至 URL 查询参数（结合 `@tanstack/react-router` 类型化 search schema），刷新或复制排障链接可精确还原同一现场；已有数据下的翻页与筛选保持在屏表格可读并叠加轻量在途提示，不退回全屏空白骨架。
3. **五语种词包对齐、几何稳态与高危防呆**：
   - 同步维护 `en`、`zh-Hans`、`zh-Hant`、`ja`、`ko` 五语种词条与 `{param}` 占位符，按 `:lang()` 路由地区正统 CJK 字族；
   - 容量遥测、迁移进度、在线连接数、UID 与时间戳统一启用 `tabular-nums`；破坏性操作（永久销毁、强制切流、吊销凭据）默认聚焦安全取消侧并清晰展示影响半径（如 `DeleteImpactCard` / 迁移预检报告）。

## 二、验证命令（Linux 环境的 `console/` 下执行）

| 命令 | 用途 |
|---|---|
| `pnpm run api:generate` / `pnpm run api:check` | 从后端聚合 OpenAPI 规范重新生成或校验 `src/lib/api-generated.d.ts` |
| `pnpm run lint` | 运行 ESLint 与 `@tanstack/eslint-plugin-query` 静态规则检查 |
| `pnpm run knip` | 检测未使用的导出、死文件与冗余依赖 |
| `pnpm run test:i18n` | 校验五语种词包完整性 |
| `pnpm run test` | 运行五语种检查与 Vitest Headless Chromium 真实浏览器组件/交互测试 |
| `pnpm run build` | 执行 `tsc -b` 严格类型检查与 Vite 8 生产构建 |
