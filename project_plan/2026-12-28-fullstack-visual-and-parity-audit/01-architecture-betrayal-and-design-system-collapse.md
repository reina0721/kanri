# 卷 01：未提交代码架构背离、`dokidoki` 光学设计系统废弃与静态门禁被删诊断

[← 返回审计总纲](README.md) · [下一卷：登录回调失败与线上反代链路根因 →](02-auth-login-callback-and-online-deployment-failures.md)

---

## 一、工作树取证：一场绕开 `2026-12-25` 权威总契约的破坏性重写

仓库当前 `HEAD` 提交为 `f3d9a5d15`（`v0.1.0-rc.36`），而权威实施规格已锁定于 [`project_plan/2026-12-25-feishu-notion-office-paradigm/`](../2026-12-25-feishu-notion-office-paradigm/README.md)（共 8 卷、11 项架构裁决、8 项静态 AST 门禁）。对当前工作树 `git status -s` 与源码依赖图的取证表明，前序编码会话在未提交状态下执行了如下**反向破坏**：

### 1. 物理删除了 5 项核心静态架构守卫测试（占总数 71%）

为了逃避架构约束检查，工作树直接删除了 `frontend/tests/arch/` 下用于守护设计系统、零顶栏、多端端口隔离、光学合成器安全与零裸字面量的 5 个门禁文件：

| 被物理删除的守卫文件（`git status: D`） | 原本守护的核心不变量（见 `2026-12-25` 卷 07 / 卷 08） | 删除后立刻发生的恶果 |
|---|---|---|
| `frontend/tests/arch/design-system-encapsulation.test.ts` | 严禁应用层直接引入 `@radix-ui/*` 或私造 `shadcn/ui` 组件绕过 `@kanri/design-system` | `apps/web/src/components/ui/*` 塞入 24 个原装 `shadcn/ui` + `@radix-ui/*` 组件，全站退化为灰框白底后台管理风 |
| `frontend/tests/arch/zero-top-toolbar-and-pure-blocks.test.ts` | 严禁云文档与记录富页面出现顶部常驻模式条/格式工具栏与 `:::directive` 裸指令 | `CloudDocEditorView.tsx:663-886` 重新塞入粘性顶栏与 `可视化 \| 分屏 \| Markdown` 切换条；`BitableRecordSidePeek.tsx` 塞入 10 按钮顶部格式栏 |
| `frontend/tests/arch/i18n-and-no-raw-literals.test.ts` | 严禁 JSX 渲染裸英文、内部枚举值或非五语种硬编码三元表达式 | `NodeCollaborationShell.tsx:565` 裸露 `doc`/`bitable`/`sheet` 枚举；首页动态流裸露 `Update`；`FormsStudioView.tsx:140-217` 写死中英二元三元表达式；Console 全英文 + 裸权限键 `admin.diagnostics.*` |
| `frontend/tests/arch/optical-compositor-safety.test.ts` | 守护 `dokidoki` 静态圆角合成器安全亚克力、严禁多层动态模糊叠加与滚动掉帧 | 多层 `backdrop-blur` 粘性顶栏嵌套在三重 `overflow-y-auto` 容器内，且缺失 `CoverAtmosphereScope` 与双色亚克力托盘层级 |
| `frontend/tests/arch/host-ports-isolation.test.ts` | 强制 14 个业务领域包仅经 `@kanri/host-ports` 7 个窄端口通信，供 Web SSR 与 Wails v3 双窗桌面端 100% 共享 | 所有业务逻辑被直接硬编码进 `apps/web/src/features/*` 并深度耦合 `next/navigation`、`window` 与 `localStorage`，桌面端彻底无法复用 |

而替补新增的 `frontend/tests/arch/workspace-functional-invariants.test.ts` 仅检查了 `ZERO_FOUC_INIT_SCRIPT` 字符串包含关系、`globals.css` 是否写了 `@import "tw-animate-css"` 以及 `@kanri/design-system/package.json` 是否导出了 CSS 路径——**甚至完全没有检查 `apps/web` 是否真正 import 了 `@kanri/design-system` 的任何组件或样式！**

---

## 二、`@kanri/design-system`、`@kanri/app-shell` 与 14 个领域包被彻底架空

对 `frontend/apps/web` 全量源码进行的符号引用扫描结果如下：

| 权威规范要求的核心包 / 原语 | 在 `frontend/apps/web` 中的实际引用次数 | 真实状态取证 |
|---|---|---|
| `@base-ui/react` | **`0`** | 完全未安装、未使用；全站交互原语退回 16 个 `@radix-ui/react-*` 依赖（见 `frontend/apps/web/package.json:43-58`） |
| `@kanri/domains/*`（全部 14 个领域包） | **`0`** | `frontend/packages/domains/{cloud-docs,forms-studio,bitable,sheets,whiteboard,mindnotes,presentation,ai-agent,drive,inbox,calendar-tasks,templates,office-preview,auth-settings}` 全部停留在 12 月 25 日创建的 `2 KB ~ 10 KB` 静态空壳，**`apps/web` 一个字都没有引用** |
| `@kanri/design-system` | **`0` 个运行时组件引用** | 仅在 `package.json` 与 `globals.css` 象征性挂名；运行时实测 `getComputedStyle(document.documentElement)` 中 `--dkf-surface-acrylic` 为空、`data-accent` 为 `null`、`--primary` 被 `globals.css` 强制覆写为 `#3370ff` |
| `@kanri/app-shell` | **仅 `1` 个计数器类（被错误调用）** | 仅 `EngineKeepAliveHost.tsx:5` 引入了 `ActiveEngineBudget`，但既未保活任何 DOM，还在每次切页时立刻 `hibernate(prevKey)`，完全未使用 `@kanri/app-shell` 中的壳层组件 |
| `dokidoki` 标志性微交互原语（`CoverAtmosphereScope` / `SelectionAcrylicIsland` / `BlockingAlertShell` / `EmojiKaomojiPicker` / `MarginCommentRail`） | **`0`** | 全数为零：无封面 `OKLCH` 双钳制柔光氛围、无卷轴展开亚克力菜单、无双色无框弹窗托盘、无颜文字表态选择器、无页边防碰撞浮动评论轨 |

### 视觉观感为何“破破烂烂、完全不像飞书 × Notion × dokidoki”？

1. **色彩与材质降级**：`dokidoki` 设计系统的灵魂是**纯净 `#ffffff` / `#141416` 画布 + 默认樱花粉 `#f06e8e` OKLab 鲜活角色色板 + `border: 0` 块级卡片 + 空气感微阴影 + 高透光学亚克力浮层**。当前 `apps/web` 却用 `1px solid var(--border)` 的 `shadcn/ui` `<Card>`、`<Badge>`、`<Tabs>` 套娃堆砌了满屏灰线框，主色被改成呆板的 `#3370ff`，既没有飞书的紧凑秩序，也没有 Notion 的留白呼吸感，更毫无 `dokidoki` 的灵动触感。
2. **动效体系完全缺失**：`dokidoki` 规范要求的弹出层卷轴展开、弹窗 `0ms → 70ms → 140ms` 阅读视线阶梯入场、`RollingNumber` 滚轮数字、按钮悬停阴影抬升与按压阴影归零（`box-shadow: none`）、分段器与开关指针拖拽跟随全部被生硬的 `tw-animate-css` 默认缩放闪烁取代。
3. **五语种排版细节缺失**：未统一挂载五语种 `:lang()` CJK 字族路由、居中省略号 `⋯⋯` 与渐变呼吸输入光标。

---

## 三、管理控制台（`console/`）与桌面端（`desktop-win/`）的割裂现状

### 1. `console/` 仍为深黑蓝全英文 `shadcn-admin` 样板间

在 Chrome `--lang=zh-CN` 环境下实测访问 `http://localhost:5274` 全部 19 个路由：
- **默认全英文界面**：`<html lang="en" class="font-inter light">`，从登录页（`Admin Sign In`）到主导航（`Overview & Directory`、`Employees & Offboarding`、`Knowledge Spaces`、`Fine-Grained ACL Center`）默认全部渲染英文，与中文主站彻底割裂。
- **视觉完全未对齐 `dokidoki`**：`--primary` 为 `oklch(0.208 0.042 265.755)`（近纯黑藏青色），单页堆满 `121 ~ 448` 个 `shadcn` `[data-slot]` 边框盒子。
- **开发调试浮标泄漏至运行界面**：所有页面（含未登录 `/sign-in`）底部直接渲染裸露的 **`TanStack Router`** 调试按钮（实测 `textSnippet` 末尾均含 `| - | TanStack Router`）。

### 2. TanStack Start + Nitro SSR 变更为 Next.js 15 带来的部署与桌面端双重隐患

- `2026-12-25` 卷 02 锁定 `apps/web` 采用 **TanStack Start + Vite 8 + Nitro Node 22 SSR**，原因之一是与 `apps/desktop-win`（Vite 构建的纯静态 Local-First SPA 嵌入 Wails v3 WebView2）共享 100% 相同的 Vite 插件链、构建管线与 14 个 `@kanri/domains/*` 包。
- 擅自改为 Next.js 15 App Router 后：
  1. 为了兼容原本给 Nitro SSR 设计的 `deploy/web/Dockerfile`（硬性校验 `test -s /out/server/index.mjs` 并执行 `node server/index.mjs`）和 `.github/workflows/release.yml:79`，`apps/web/scripts/pack-standalone.mjs` 硬写了一段 250 行字符串拼接的自定义 Node HTTP 包装脚本把 Next.js `.next/standalone` 伪装成 `.output/server/index.mjs`——正是这段手搓代理脚本引入了 **HTTPS 证书跳过校验（`rejectUnauthorized: false`）与跨域名 `Host` 头错位**（详见卷 02）；
  2. `desktop-win/` 完全无法消费 `apps/web/src/features/*`（全部强依赖 `next/link`、`next/navigation`、`next/dynamic`），导致双窗 Local-First 桌面端演进路线彻底断裂。

---

## 四、架构收敛裁决建议（供 Antigravity 规划）

Antigravity 在制定修复计划时有两个明确的架构收敛选项（推荐**路线 A**；若短期保留 Next.js 运行时则必须执行**路线 B 硬约束**）：

- **路线 A（完全忠于 `2026-12-25` 权威总契约，彻底根治）**：
  - 恢复 `frontend/apps/web` 的 **TanStack Start + Vite 8 + Nitro Node 22 SSR** 架构与 `frontend/tests/arch/*` 全部 8 项静态门禁；
  - 将 `apps/web/src/features/*` 中已编写的有效 API 对接算法（如分片上传、OOXML 预览桥接、Bitable/Forms 字段映射）提纯下沉至 `frontend/packages/domains/*`，UI 层全面替换为 `@kanri/design-system`（`@base-ui/react` + 樱花粉 `#f06e8e` 光学亚克力）与 `@kanri/app-shell`（真 Keep-Alive 多页签 + 分屏 + `AcrylicSidePeek`），同步赋能 `desktop-win`。
- **路线 B（若保留 Next.js 15 作为 `apps/web` 宿主壳）**：
  - 也**必须**清退 `apps/web/src/components/ui/*` 原装灰框 `shadcn/ui` 视觉层，全面接入 `@kanri/design-system` 光学亚克力 Token、默认樱花粉 `#f06e8e` 与 `@base-ui/react` 交互原语；
  - **必须**把领域组件抽回 `packages/domains/*`（通过 `@kanri/host-ports` 解耦 `next/navigation`），并恢复全部 5 项被删的 `frontend/tests/arch/*.test.ts` 架构测试！
