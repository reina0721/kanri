# Kanri Frontend

Kanri 统一前端 pnpm Monorepo，采用 `project-dokidoki` 单向分层架构与原汁原味光学亚克力设计系统（默认清透樱花粉 `#f06e8e`），同源驱动 Web 混合 SSR 工作台（`apps/web`）与 Windows 双窗 Local-First 桌面端（`apps/desktop-win`）。

## 目录结构

- `packages/host-ports`：零 React 跨宿主窄插口（含 `WindowChromePort`、`LocalFirstVaultPort`、Web 与 Wails v3 适配器）
- `packages/contracts-sdk`：基于后端聚合 OpenAPI 3.1 与 `site/config` 自动派生的强类型客户端与 16 频道实时池
- `packages/i18n`：五语种（`zh-Hans / zh-Hant / en / ja / ko`）协商与本地化格式器
- `packages/design-system`：光学亚克力原语、7 套 OKLab 色板与 `:lang()` 正统 CJK 字族
- `packages/app-shell`：飞书双轨多页签分屏壳层与 `Active Engine Cap = 3` 后台页签休眠调度器
- `packages/domains/*`：14 个自治办公与协作业务域（云文档、专业表单、多维表格、电子表格、无限白板、思维笔记、沉浸演示、AI 助手 & Agent、物理云盘、单核 Office 预览、日程任务、收件箱、模板中心、认证与外观设置）
- `apps/web`：TanStack Start + Nitro Node 22 SSR/CSR 混合宿主（`/_web/healthz`、`/share/:token` 与 `/form/:token` 原生 SSR）
- `apps/desktop-win`：Wails v3 双窗静态 SPA（无边框主工作台窗口 + 460×680 托盘同步浮窗），构建产物输出至 `desktop-win/internal/webui/dist`

## 常用命令

```sh
pnpm run sync:openapi
pnpm run sync:site-config
pnpm run test:arch
pnpm run typecheck
pnpm run build
pnpm run build:desktop
```
