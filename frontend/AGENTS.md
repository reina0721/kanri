# frontend/AGENTS.md — Kanri 统一前端工作区工程契约

本工作区是 Kanri 面向终端用户的根级 `frontend/` pnpm Monorepo（1:1 对齐 `project-dokidoki` 单向包拓扑），统一承载 `apps/web`（TanStack Start + Nitro Node 22 混合 SSR/CSR）与 `apps/desktop-win`（Wails v3 双窗二合一静态 SPA，产物定向嵌入 `desktop-win/internal/webui/dist`）。

## 核心工程红线

1. **单向无环依赖**：`packages/host-ports` ← `packages/contracts-sdk` ← `packages/i18n` ← `packages/design-system` ← `packages/app-shell` ← `packages/domains/*`（14 个自治业务域严禁横向互导）← `apps/{web,desktop-win}`。
2. **设计系统绝对封装**：除 `packages/design-system` 外禁止直接导入 `@base-ui/react`、`@radix-ui/*`、`sonner` 或任何兼容垫片；默认保留 `#ffffff` / `#141416` 零色雾画布与 `#f06e8e` 樱花粉主色。
3. **云文档纯 Notion 零顶栏铁律**：`packages/domains/cloud-docs` 严禁引入顶部格式工具栏或向正文插入 `:::directive` 裸指令文本。
4. **五语种与零裸英文 AST 门禁**：全树 `.tsx` 均经 `tests/arch/i18n-and-no-raw-literals.test.ts` 校验 `zh-Hans / zh-Hant / en / ja / ko` 词包对齐与零裸英文。

## 验证命令（Linux Node 22 环境）

```sh
pnpm run sync:openapi:check
pnpm run sync:site-config:check
pnpm run test:arch
pnpm run typecheck
pnpm run build
pnpm run build:desktop
```
