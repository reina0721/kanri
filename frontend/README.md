# Kanri Frontend

Kanri 统一前端 pnpm Monorepo（Node 22+、`pnpm@12.26.0`），基于单向无环共享包层同源驱动 Vite 8 + TanStack Router 协同工作台（`apps/web`）与 Wails v3 双窗及 `460×680` 托盘同步静态 SPA（`apps/desktop-win`）。

## 目录结构

- `apps/web`：Vite 8（Rolldown/Oxc）+ TanStack Router（`autoCodeSplitting`、`defaultPreload: 'intent'`）+ React 19 + Tailwind CSS v4 独立协同工作台；基于 `shadcn/ui`（Radix UI 原语）、`@tanstack/react-query`、`openapi-fetch`、`zustand`、`motion` v12、`vaul`、`minisearch` 与 `react-hook-form` + `zod`，内置 TipTap v3 + Yjs 云文档、Univer Sheets 电子表格、多维表格（Bitable）、专业表单、Excalidraw 无限白板、`@xyflow/react` 思维笔记与全格式 DLP 预览器；生产构建经 `vite build && node scripts/build-server.mjs` 输出由 Hono + `@hono/node-server` + `http-proxy-3` 驱动的自包含运行时 `.output/server/index.mjs`，提供 `/_web/healthz` 探针、`/api/runtime-env`、HTTP/SSE/WS 透明代理以及 `/share/:token`、`/form/:token` 服务端 OG `<meta>` 注入。
- `apps/desktop-win`：基于 `@kanri/design-system`、`@kanri/app-shell` 与 `packages/domains/*` 的 Wails v3 双窗主工作台与 `460×680` 托盘同步浮窗静态 SPA（Vite 8 + React 19），经 `pnpm run build:desktop` 输出至 `desktop-win/internal/webui/dist` 供 Go 二进制内嵌。
- `packages/host-ports`：零 React 跨宿主窄接口（`WindowChromePort`、`LocalFirstVaultPort` 及 Web / Wails v3 适配器）。
- `packages/contracts-sdk`：基于后端聚合 OpenAPI 3.1 与 `site-config` 自动派生的强类型契约客户端与实时事件池。
- `packages/i18n`：五语种（`zh-Hans`、`zh-Hant`、`en`、`ja`、`ko`）协商与本地化格式器。
- `packages/design-system`：基于 `@base-ui/react` 的光学亚克力原语、OKLab 色板与 `:lang()` CJK 字族。
- `packages/app-shell`：双轨多页签分屏壳层与 `Active Engine Cap = 3` 后台页签休眠调度器。
- `packages/domains/*`：14 个自治办公与协作业务域（云文档、专业表单、多维表格、电子表格、无限白板、思维笔记、演示模式、AI 助手与 Agent、物理云盘、单核 Office 预览、日程任务、收件箱、模板中心、认证与外观设置），彼此零横向导入。
- `tests/arch`：包依赖边界、五语种深层键对齐、OpenAPI/站点配置契约派生与 TanStack Router 路由完整性自动化门禁。

## 运行与代理

开发态通过 Vite 8 HMR（`vite --host 0.0.0.0 --port 5173`）在 `:5173` 启动，生产态通过 `.output/server/index.mjs`（Hono + `@hono/node-server` + `http-proxy-3`）启动；两者均提供 `/_web/healthz` 与 `/api/runtime-env`，透明转发 `/api/*`（`/api/runtime-env` 除外，含 WebSocket/SSE）、`/collab/*`、`/healthz` 与 `/readyz` 至 `KANRI_API_TARGET`（默认 `http://127.0.0.1:30000`），并保留客户端原始 `Host` 与转发头以维持 WebAuthn、SSO 回调与 Origin 校验一致；生产态同时对 `/share/:token` 与 `/form/:token` 执行服务端 OG `<meta>` 注入。

## 常用命令

```sh
pnpm run dev
pnpm run sync:openapi
pnpm run sync:openapi:check
pnpm run sync:site-config
pnpm run sync:site-config:check
pnpm run test:arch
pnpm run typecheck
pnpm run build
pnpm run build:desktop
pnpm run verify
```
