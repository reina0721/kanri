# 卷 04：`web/` 知识工作区架构重塑与器物级交互底座

[← 上一卷：后端微内核与扩展叶自治](03-backend-microkernel-and-leaf-autonomy.md) · [返回总纲](README.md) · [下一卷：可视化双模编辑与 1C1G Office →](05-knowledge-editing-and-1c1g-office-evolution.md)

`web/` 是团队成员每天高频停留、浏览资料树、阅读长文、预览多格式资产与协同编辑的核心产品门面。实证审计表明，当前 `web/` 虽然功能覆盖面很广，但底层仍建立在早期 `perber/leafwiki` + 散装 `shadcn/ui` 的单层扁平骨架之上：118 KB 单体 `index.css`、首屏无防闪白引导脚本、无五语种 `:lang()` CJK 字族路由、26 KB 手写 `types.ts` 影子 DTO、串行请求瀑布流以及 `FolderView`（85 KB）/ `DocumentView`（77 KB）等巨型组件，限制了交互灵气与长期可维护性。

本卷结合 `frontend-system-composition`、`frontend-design-mindset`、`master-craft-rauno-emil`、`master-web-roe-harris`、`master-react-abramov-vercel` 与 `master-design-world-and-delight`（及可选挂载的光学材质体系），规划 `web/` 的工程底座与视觉器物重塑方案。

## 一、从扁平 `src/` 演进至单向多包工作区架构

对标 `project-dokidoki/frontend/` 经过实战验证的单向包隔离拓扑，在 `web/`（pnpm Workspace）内按依赖方向自底向上拆分为职责纯粹的内部包，并通过 `dependency-cruiser`、Oxlint 与 `tests/arch/*` 锁定单向无环边界：

```mermaid
flowchart BT
    Host["packages/host-ports\n纯 TS 宿主窄插口（存储 / 在线状态与分包漂移重载 / 剪贴板 / 快捷键 / 窗口安全区）"]
    SDK["packages/contracts-sdk\n纯 TS OpenAPI 派生客户端 · Step-Up 单飞续接 · WS/SSE 实时频道池 · CAS 分片上传引擎"]
    I18N["packages/i18n\n五语种协商 · 日期/字节/相对时间本地化格式器"]
    DS["packages/design-system\n首帧防穿帮 CSS 与预编译色板 · OKLab 令牌 · 五语种 CJK 字族 · 触底收影原语 · 中层空间编排容器"]
    Shell["packages/app-shell\n通透侧边空间树 Dock · 顶栏命令搜索 · 跨路由后台上传胶囊 · 离线/版本漂移横幅 · Step-Up 宿主"]
    Domains["packages/domains/*\nspaces-explorer · doc-stage · visual-editors · multi-viewers · collab-comments · shares · settings"]
    App["apps/workspace（或根入口组装层）\n路由级按需分包 · 并行数据预取 · PWA 离线只读策略"]

    SDK --> Host
    DS --> I18N
    Shell --> DS
    Shell --> SDK
    Domains --> Shell
    App --> Domains
```

### 各层核心解耦收益

1. **`packages/host-ports`（零 React / 零裸浏览器全局对象泄漏）**：
   - 收拢 `localStorage`（含同步只读 `peekJSON` 及单键体积护栏，杜绝把大文件 `Blob` 塞入持久键值）、`navigator.onLine`、线上发版后懒加载分包漂移（`ChunkLoadError` / `vite:preloadError`，执行**在线门控 + `30s` 时间窗去重单次静默刷新续接**）、剪贴板与快捷键监听；
   - 让未来桌面端嵌入视图或离线测试无需 mock 零散全局 `window.*`。
2. **`packages/contracts-sdk`（彻底消灭 26 KB `lib/api/types.ts` 影子 DTO）**：
   - 直接从后端 `final-openapi.yaml` 生成 `openapi.d.ts`，所有领域查询与变更函数直接消费 `components['schemas']` 编译期派生类型；
   - 将当前 `lib/upload/uploadManager.ts`（`hash-wasm` 流式 SHA-256 去重探测 + `p-limit` 有界并发分片续传 + 忽略规则预检）沉淀为与 UI 解耦的纯 TS 传输状态机，通过 `useSyncExternalStore` 供跨路由顶栏/底角上传胶囊实时订阅，切换路由或进出设置页绝不中断后台上传。
3. **领域词包就近自治（终结 488 KB 全站单文件 JSON 阻塞）**：
   - 将 `src/locales/*/kanri.json`（每语种 90–110 KB）拆分为 `design-system`、`app-shell` 极小公共词包 + 各 `packages/domains/<domain>/locales/{en,zh-Hans,zh-Hant,ja,ko}.json` 领域词包，当前激活语言首屏直载，切换非默认语种或进入低频设置域时按需加载，由 `tests/arch/i18n-parity.test.ts` 守护五语种键集与 `{param}` 占位符 100% 对齐。

## 二、清退 118 KB 单体 `index.css`，确立清透温润的知识舞台视觉世界

### 1. 首帧零闪白（Zero-FOUC）与五语种 `:lang()` CJK 字族系统

- **改造 `index.html` 首帧防线**：
  - 移除当前硬编码的 `<meta name="theme-color" content="#18181b" />` 与挂载后才跑的 `useLayoutEffect` 切主题逻辑；
  - 在 `<head>` 最前端注入极轻量内联关键防穿帮 CSS（同步定死浅色净白 `#ffffff` / 深色温润曜黑 `#141416` 画布底色、前景色、`color-scheme`，并以 `:where(svg:not([width]):not([height]):not([class]):not([style]))` 兜底裸图标），紧接阻塞式无依赖引导脚本读取本地主题与角色主色偏好、注入预编译 `<style data-kanri-palette="true">` 双态衍生色板并同步 `<meta name="theme-color">`，实现刷新首帧 `0ms` 零闪白、零水合内联样式冲突。
- **五语种 `:lang()` 地区正统 CJK 字族与度量校准**：
  - 配备度量校准西文回退字族，消除字体加载前后的行高抖动；
  - 按 `:lang(zh-Hans)`、`:lang(zh-Hant)`、`:lang(ja)`、`:lang(ko)`、`:lang(en)` 分别路由思源黑体/苹方/微软雅黑/微軟正黑/ヒラギノ角ゴ/Apple SD Gothic Neo 等地区正统字族；正文开启 `text-autospace: normal` 中西文自动微间距，标题开启 `text-wrap: balance`，中日文统一采用垂直居中省略号 `⋯⋯`。

### 2. 三级无框/轻界表面纵深与知识库器物质感

告别传统企业网盘满屏灰框套白框的拥挤感，建立适合每日数小时沉浸阅读与资料整理的视觉秩序：

- **L0 纯净阅读与目录主画布**：浅色态保持 90%+ 面积纯净高明度画布（零全局主题色雾污染），文件网格卡片与长文阅读舞台在静息态自然融于画布；细指针悬停文件卡片时轻盈微浮、亮出银灰空气柔影与主题色文件名；
- **L1 悬浮导航栏与温润双层托盘浮层**：侧边空间目录树、命令面板（`Ctrl+K`）、下拉选择器与右键菜单采用高可读性的清透光学浮层（支持 `prefers-reduced-transparency` 与 `prefers-contrast: more` 自动退守高对比实心表面）；关键确认弹窗（如移动冲突、删除进回收站、提交审批、放弃草稿）采用**无框双层托盘结构**（上半温润信纸阅读区 + 下半通透操作底托 + 交界空气微柔影，零生硬 `1px` 分割横线）；
- **L2 内凹交互槽**：搜索框、路径跳转栏、编辑器模式分段切换器（`Segmented`）与属性胶囊采用极浅无色相内凹槽底与细腻内凹微影，聚焦时以底部中心展开指示条或柔和呼吸光晕回应。

## 三、中层空间编排、器物触觉与拆解 80KB 巨型视图

在 `packages/design-system` 中沉淀六个解决真实交互痛点的中层原语，借此将 `FolderView.tsx`（85 KB）与 `DocumentView.tsx`（77 KB）拆解为薄装配容器（单文件 `< 12 KB`）：

1. **`CompositeNodeCard` / `CompositeNodeRow`（主热区铺满 + 子区域焦点礼让）**：
   - 根节点使用 `<article>` 或 `<li>`，文件名主链接经 `::after` 铺满整行/整卡点击热区（零外层 `role="button"` 包裹内部 `<button>` 的无障碍违规）；
   - 星标收藏、快速分享、签出锁徽章、最后修改人头像与更多菜单作为平级兄弟节点抬高 `z-index`；当指针滑入修改人或星标等子热区时，主文件名自动退回常规墨色（`:has([data-sub-action]:hover)` 焦点礼让）。
2. **`AsyncStage`（120ms 快请求静默 + 第 0 帧同格骨架接棒 + SWR 保活刷新）**：
   - 消除 `App.tsx` 与空间切换时的居中孤立转圈闪烁：热缓存与本地快响应 `< 120ms` 直接出内容；首次空白冷加载呈现与目录列表、网格缩略图、Markdown 正文、Office 画布 `1:1` 几何对齐的同相净灰骨架，数据落定当帧在 `grid-area: 1 / 1` 内完成骨架消隐与内容 `--ease-out-max` 显影；
   - 目录内切换排序列（名称/大小/版本/修改时间）或过滤标签时，保持在屏条目可读并由 `FluidCollection`（React 19.3 `<ViewTransition>`，单屏 24 项上限保护）平滑滑向新位置，绝不拆毁页面闪回骨架。
3. **器物级控件手感（触底收影、非遮挡加载态、跟手拖拽与滚轮数字）**：
   - **实心按钮悬停抬影与按下触底收影**：主动作按钮按下瞬间伴随轻微下沉即刻收拢底影（`box-shadow: none`）；异步提交态锁定盒宽、保持文案 100% 清晰可读并在底缘滑行纤细不定态流光（用 `aria-busy="true"` 与显式 `disabled` 严格区分）；
   - **直接跟手拖拽分段器（`Segmented`）与开关（`Switch`）**：用于「列表 / 网格」切换与编辑器「可视化 / 分屏 / 源码」三态切换，支持激活滑块 `setPointerCapture` `1:1` 跟手拖拽磁吸落位（遵守 `offsetLeft/offsetWidth` 布局测量与主键位掩码防幽灵拖拽四条状态机底线）；
   - **`RollingNumber` 纵向翻牌数字**：用于空间修订号（`Rev`）、文档版本计数、上传队列完成数与评论计数，结合 `tabular-nums` 传达清脆的增减方向感；
   - **舞台视线阶梯与快收退场**：确认提示窗按“语义图标弹入（`0ms`）→ 标题轻滑（`70ms`）→ 说明与操作栏落位（`140ms`）”牵引视线；右键上下文菜单及级联子菜单保持 `0ms` 瞬发；所有浮层退场首帧立即 `pointer-events: none` 并冻结载荷至离场完成。

## 四、`web/` 自动化前端架构守卫矩阵（`web/tests/arch/*`）

将团队设计共识转化为每次 `pnpm run arch:check` 自动执行的 6 类红灯负向对照守卫：

1. `boundaries.test.ts`：校验 `host-ports <- contracts-sdk <- i18n <- design-system <- app-shell <- domains/*` 单向导入，拦截跨域私有导入与巨型桶文件整包静态拉入；
2. `openapi-contract-derivation.test.ts`：拦截业务域手写重复后端 DTO 接口，强制从 `contracts-sdk` 派生；
3. `host-ports-isolation.test.ts`：拦截 `domains/*` 与 `app-shell` 直接裸调 `localStorage`、`sessionStorage`、`document.cookie`；
4. `design-system-encapsulation.test.ts`：校验无障碍交互嵌套合法性（拦截 `<button>` / `<a>` / `role="button"` 非法父子嵌套）及第三方无头 UI 依赖收敛于 `design-system`；
5. `optical-and-motion-safety.test.ts`：校验 `backdrop-filter` 层不直接过渡圆角/宽高，且 `prefers-reduced-motion` 双轨规则未用全局 `* { animation-iteration-count: 1 !important }` 误杀加载旋转器与不定态进度条；
6. `i18n-parity.test.ts`：校验全部模块五语种词包键集、`{param}` 占位符与 `:lang()` CJK 字族声明完整闭合。
