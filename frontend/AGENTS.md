# frontend/AGENTS.md — Kanri 统一前端工作区工程契约

`frontend/` 是 Kanri 面向终端用户的根级 pnpm Monorepo（Node 22+、`pnpm@12.26.0`），同源承载 `apps/web` 与 `apps/desktop-win` 两个客户端宿主以及共享包层，通过后端聚合 OpenAPI 3.1 与 `site-config` 机器契约对接服务端。

## 宿主形态与能力范围

- **`apps/web`（Vite 8 + TanStack Router 独立协同工作台与 Hono BFF）**：基于 Vite 8（Rolldown/Oxc）、TanStack Router（`autoCodeSplitting`、`defaultPreload: 'intent'`）、React 19、Tailwind CSS v4、`shadcn/ui`（Radix UI 原语）、`@tanstack/react-query`、`openapi-fetch`、`zustand`、`motion` v12、`vaul`、`minisearch` 与 `react-hook-form` + `zod`；开发期由 Vite 8 HMR 在 `:5173` 提供 `/_web/healthz`、`/api/runtime-env` 并代理 `/api/*`（`/api/runtime-env` 除外，含 WebSocket/SSE）、`/collab/*`、`/healthz` 与 `/readyz` 至后端 `:30000`，生产期通过 `vite build && node scripts/build-server.mjs` 输出由 Hono + `@hono/node-server` + `http-proxy-3` 驱动的自包含运行时 `.output/server/index.mjs`（提供 `/_web/healthz` 探针、`/api/runtime-env`、HTTP/SSE/WS 透明代理以及 `/share/:token`、`/form/:token` 服务端 OG `<meta>` 注入）。内置 TipTap v3 + Yjs 云文档、Univer Sheets 电子表格、多维表格（Bitable）、专业表单、Excalidraw 无限白板、`@xyflow/react` 思维笔记与全格式 DLP 预览器（PDF、OOXML/传统 Office/ODF、CodeMirror 6、Markdown/KaTeX/Mermaid、EPUB、邮件、压缩包、媒体与动态水印），并通过 Carbon GDSF-Landlord 引擎调度与 React 19 `<Activity>` 维持多页签保活。
- **`apps/desktop-win`（Wails v3 双窗与 `460×680` 托盘同步静态 SPA）**：基于 Vite 8、React 19 与 `@kanri/design-system`、`@kanri/app-shell`、`@kanri/domains/*` 构建，经 `pnpm --dir frontend run build:desktop` 将产物输出至 `desktop-win/internal/webui/dist` 供 Go `//go:embed` 内嵌。

## 架构边界与运行因果

1. **单向无环包拓扑与业务域隔离**：
   - `packages/host-ports`（零 React 跨宿主窄接口）← `packages/contracts-sdk`（零视图框架强类型 SDK 与实时池）← `packages/i18n`（五语种协商与本地化格式器）← `packages/design-system`（领域与传输无关的 `@base-ui/react` 光学亚克力原语与 OKLab 色板）← `packages/app-shell`（双轨多页签分屏壳层与 `Active Engine Cap = 3` 休眠调度）← `packages/domains/*`（14 个自治业务域，彼此零横向导入）← `apps/{web,desktop-win}`；`packages/*` 不反向依赖 `apps/*`，确保宿主演进不污染共享底座（由 `depcruise` 与 `tests/arch/boundaries.test.ts` 校验）。
2. **机器契约派生与零手写影子 DTO**：
   - `packages/contracts-sdk/src/generated/{openapi,site-config}.d.ts` 由后端生成契约同步产出；`apps/web` 通过 `openapi-fetch` 消费 `@kanri/contracts-sdk/generated`，在编译期消除前后端字段漂移（由 `tests/arch/openapi-contract-derivation.test.ts` 与 `sync:*:check` 校验）。
3. **场域界面封装、零闪屏启动与挂载唯一性**：
   - `apps/web` 的基础交互原语统一收敛于 `src/components/ui/*`（`shadcn/ui` Radix 封装），在 `index.html`（经 `vite.config.ts` 注入 `ZERO_FOUC_INIT_SCRIPT`）写入首帧主题、强调色、动效偏好与语种初始化脚本避免首屏闪白；响应式布局不为桌面与移动分支重复挂载同一页面子树，避免后台双开协同连接；云文档保持无顶部格式栏的块级画布与斜杠/气泡交互，不向正文写入裸指令标记。
   - `apps/desktop-win` 与共享业务域包通过 `@kanri/design-system` 复用统一视觉原语与 `:lang()` 正统 CJK 字族。
4. **五语种全量对齐与路由完整性**：
   - `apps/web/src/locales/{zh-Hans,zh-Hant,en,ja,ko}/`、`packages/app-shell/locales/` 与 `packages/domains/*/locales/` 保持五语种深层键一致；App Rail 导航、静态/动态页面与代理路由处理程序由 `tests/arch/i18n-parity.test.ts` 与 `tests/arch/route-integrity.test.ts` 持续核验。

## 验证命令（Linux Node 22+ 环境）

在仓库根目录执行 `pnpm --dir frontend run <script>`，或在 `frontend/` 内直接运行：

```sh
pnpm run sync:openapi:check
pnpm run sync:site-config:check
pnpm run test:arch
pnpm run typecheck
pnpm run build
pnpm run build:desktop
```

全量收口（含依赖图、Oxlint/ESLint、架构与单元测试及双端构建）运行 `pnpm run verify`。
