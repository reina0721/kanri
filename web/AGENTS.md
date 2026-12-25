# web/AGENTS.md — Kanri 知识工作区客户端工程指南

本文件说明 `web/` 知识工作区客户端（面向团队成员日常资料浏览、可视化优先双模编辑、1C1G 纯前端高保真 Office 预览与现代多模态实时协作舞台）的架构边界、视觉交互认知挂载、重型工业内核分包约定及验证入口。顶层推演、全链路违和溯源走查与创作者团队心性遵循 [`autonomous-thinking-and-breakthrough`](../.agents/skills/autonomous-thinking-and-breakthrough/SKILL.md)、[`systemic-deduction-and-walkthrough`](../.agents/skills/systemic-deduction-and-walkthrough/SKILL.md) 与 [`creator-craft-ethos`](../.agents/skills/creator-craft-ethos/SKILL.md)。

> **本工作区挂载的视觉、组合与交互认知组合**：在 `web/` 设计、重构或打磨页面与组件时，协同运用 [`frontend-system-composition`](../.agents/skills/frontend-system-composition/SKILL.md)、[`master-craft-rauno-emil`](../.agents/skills/master-craft-rauno-emil/SKILL.md)、[`frontend-design-mindset`](../.agents/skills/frontend-design-mindset/SKILL.md)、[`master-react-abramov-vercel`](../.agents/skills/master-react-abramov-vercel/SKILL.md)、[`master-web-roe-harris`](../.agents/skills/master-web-roe-harris/SKILL.md)、[`master-monolith-dhh-linsley`](../.agents/skills/master-monolith-dhh-linsley/SKILL.md) 与 [`master-design-world-and-delight`](../.agents/skills/master-design-world-and-delight/SKILL.md)（当工作区选定清透光学亚克力与器物灵动语言时按需协同 [`style-luminous-acrylic-expressive`](../.agents/skills/style-luminous-acrylic-expressive/SKILL.md)）。
> **场域气质独立**：`web/` 是承载长时深度阅读、结构化创作与 GitHub 级知识库协作的核心内容舞台，追求温润通透的阅读呼吸感、三级以内无框/轻界表面纵深与细腻器物回响，不照搬 `console/` 的高密度运维审计表格形态。

## 一、工作区核心边界与体验不变量

1. **单一机器契约派生、状态归槽与单向解耦演进**：
   - 服务端接口与动态站点配置类型统一由 `pnpm run api:generate`（`src/lib/api/generated.d.ts`）与 `pnpm run site-config:generate` 派生，逐步清退 `src/lib/api/types.ts` 中手写影子 DTO 覆盖，保持前后端字段零漂移；
   - 服务端权威数据（空间树、节点元数据、版本历史、评论、ACL 解释、检索结果）优先归口 `@tanstack/react-query` 缓存与 `AbortSignal` 取消管理，消除父子串行请求瀑布流与切换闪旧帧；`stores/` 仅保留纯客户端瞬态 UI 状态与本地偏好；
   - 复合目录行与文件网格卡片采用语义容器（`<article>` / `<li>`）配合主链接 `::after` 伪元素铺满热区，星标收藏、外链分享、作者与更多菜单作为平级兄弟节点独立抬高层级并实施焦点礼让，避免嵌套交互标签破坏键盘焦点与屏幕阅读器语义。
2. **可视化优先双模编辑（Visual-First）与 1C1G 混合预览管线**：
   - Markdown（Tiptap 所见即所得 ↔ CodeMirror 6 源码）、表格数据（CSV / TSV 可视化网格 ↔ 原始文本）与结构化配置（JSON / YAML / TOML / INI / ENV / Ignore 规则可视化表单 ↔ 源码）默认提供直观的可视化编辑体验，同时保留与底层文本完全无损往返（Round-trip）的模式热切，模式切换借助同位光学微模糊平滑过渡；
   - Office 文档（Word / Excel / PowerPoint / ODF）在 1C1G 轻量部署下默认走 `@silurus/ooxml`（WASM + Canvas 2D）纯浏览器单核高保真全视口只读预览、本地 CJK 字族优先与有界流式加载，彻底卸除服务端转换与外置在线编辑容器内存峰值；需要协同编辑时，通过原生云文档（`.docx` 一键转换）或多维表格/在线电子表格（`.xlsx/.csv` 导入或原生表格）闭环；高密 DLP `ForceRaster` 密级按策略走服务端安全光栅化。
   - `@silurus/ooxml*`、`pdfjs-dist`、`@codemirror/*`、`@tiptap/*`、`mermaid`、`katex`、`epubjs` 与 `hash-wasm` 等重型工业内核保持按路由与媒介类型动态 `import()` 分包，不在首屏主包静态连坐导入，并在卸载时执行确定性 `destroy()` 句柄清理。
3. **首帧零闪白、五语种 CJK 字族路由与活体交互备忘录**：
   - 演进主题引导、色彩令牌、多剧种动效（快请求静默 + 第 0 帧同格骨架接棒、排序/视图切换 `ViewTransition` 连续滑移、触底收影、非遮挡按钮加载态、跟手拖拽分段器与脏表单双路径退出）时，先查阅工作区架构索引 [`docs/README.md`](docs/README.md) 与交互细节活体备忘录 [`docs/architecture/interaction-details-and-invariants.md`](docs/architecture/interaction-details-and-invariants.md)，在同一变更内同步维护关联组件、五语种词包（`en`、`zh-Hans`、`zh-Hant`、`ja`、`ko` + `:lang()` CJK 字族路由）及测试断言；
   - `prefers-reduced-motion: reduce` 实行双轨语义降级：收起大跨度空间位移与摇晃过冲，同时完整保活上传/加载旋转器、不定态进度条与柔和原地呼吸骨架屏。

## 二、验证命令（Linux 环境的 `web/` 下执行）

| 命令 | 用途 |
|---|---|
| `pnpm run api:generate` / `pnpm run api:check` | 从后端聚合 OpenAPI 规范重新生成或校验 `src/lib/api/generated.d.ts` |
| `pnpm run site-config:generate` / `pnpm run site-config:check` | 从 `runtimeconfig/openapi.yaml` 同步或校验公开站点配置契约 |
| `pnpm run lint` | 运行 ESLint 与 TypeScript 规则检查 |
| `pnpm run test:i18n` | 校验 `en`、`zh-Hans`、`zh-Hant`、`ja`、`ko` 五语种词条完整性 |
| `pnpm run test` | 运行站点配置检查、五语种对齐与 Vitest 单元/组件测试套件 |
| `pnpm run build` | 执行 `tsc -b` 全量严格类型检查与 Vite 8 生产分包构建 |
