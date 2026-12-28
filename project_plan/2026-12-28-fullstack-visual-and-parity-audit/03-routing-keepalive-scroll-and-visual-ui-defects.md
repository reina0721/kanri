# 卷 03：路由点击卡死、伪 Keep-Alive、五层顶栏堆叠与视觉几何崩坏实测报告

[← 返回审计总纲](README.md) · [上一卷：登录回调与线上部署故障](02-auth-login-callback-and-online-deployment-failures.md) · [下一卷：六大套件伪协同与交互报错](04-six-suites-interaction-and-fake-crdt-audit.md)

---

## 一、导轨与页签路由点击卡死（“连路由点击都有问题”）根因解剖

### 1.1 实时无头浏览器两轮复现记录

在 `1440×900` 视口下对 `http://localhost:5273` 进行的自动化真实鼠标点击巡检中，导轨路由失灵被**连续两次抓包复现**：

1. **第一轮巡检（`walkthrough1.json`）**：在 `/drive` 页面点击左侧一级导轨 `[data-testid="rail-nav-bases"]`（多维表格），等待 `2200ms` 后页面 URL **仍死锁在 `http://localhost:5273/drive`**，导轨激活态毫无变化。
2. **第三轮巡检（`walkthrough3.json`）**：从 `/spaces` 依次点击 `rail-nav-drive` → `rail-nav-bases`，通过 `document.elementFromPoint(cx, cy)` 校验命中节点确认为 `<svg>`（归属 `rail-nav-bases` 按钮内部，无遮挡层），但等待 **`4000ms`** 后，页面 URL **依然停留在 `http://localhost:5273/spaces`**！

### 1.2 四层叠加根因链

1. **HTTP/1.1 同源 6 连接池被“常驻 SSE + 每次切页 12~17 个散装请求 + 全屏 RSC 预取”瞬间打满**：
   - `AppProviders` 常驻占用 1 条 `/api/v1/events` 长连接（HTTP/1.1 下同源仅剩 5 条并发连接）；
   - 每次切换套件路由时，壳层与页面没有任何聚合 Bootstrap，瞬间并发散射 **12~17 条 `/api/v1/*` 请求**；同时侧边栏目录树与工作台列表渲染了数十个未做 `prefetch={false}` 节流的 Next.js `<Link>`，进入视口即并发抢占 RSC `?_rsc=...` 预取连接；
   - 一旦用户在请求未排空时点击下一个导轨按钮，浏览器连接队列饱和阻塞，旧页面未完成的请求集体雪崩中断。实测每次切页产生的 `net::ERR_ABORTED` 失败请求数高达 **12~17 条**：
     - 切入云文档（`10_clouddoc`）：**16 条** `/api/v1/*` `net::ERR_ABORTED`
     - 切入多维表格（`11_bitable`）：**12 条** `net::ERR_ABORTED`
     - 切入电子表格（`12_sheet`）：**12 条** `net::ERR_ABORTED`
     - 切入独立表单（`13_form`）：**14 条** `net::ERR_ABORTED`
     - 切入白板（`14_whiteboard`）：**13 条** `net::ERR_ABORTED`
     - 切入思维笔记（`15_mindnote`）：**13 条** `net::ERR_ABORTED`
     - 切入 Office XLSX 预览（`17_preview_xlsx`）：**17 条** `net::ERR_ABORTED`
2. **全站零 `loading.tsx` + 零乐观导航态反馈**：
   - 扫描 `frontend/apps/web/src/app/(workspace)/**`：**没有任何一个路由段提供 `loading.tsx` Suspense 边界**。
   - 查看 `components/shell/AppRail.tsx` 与 `features/shell-power/WorkspaceTabStrip.tsx`：激活高亮完全绑定滞后的 `usePathname()`，点击瞬间没有任何 `pendingHref` 乐观高亮或顶部微进度反馈。在 Next.js App Router 中，缺少 `loading.tsx` 时软导航必须等目标 RSC payload 拉取完成才提交路由切换，一旦 RSC 请求排队或被并发中止，用户肉眼看到的就是“点了根本没反应”。
3. **`useWorkspaceTabsSync.ts` 与路由同步的反向拉扯**：
   - `WorkspaceTabAndSplitHost.tsx`、`useWorkspaceTabsSync.ts` 在 `pathname` 变化前后双向读写页签 Store 与 `router.push`，当上一次软导航尚处于 `startTransition` 挂起态时，旧 `pathname` 触发的同步 Effect 会与新点击竞争。
4. **`EngineKeepAliveHost.tsx` 是彻底的“伪保活空壳”，且按 `Ctrl+B` 折叠侧栏会直接销毁编辑器**：
   - 对照 `2026-12-25` 总契约卷 01 强制要求的 **`Cap = 3` 重型引擎 DOM 保活池（标签页秒切零白屏、保留光标与撤销栈）**：
   - 现行 `frontend/apps/web/src/features/shell-power/EngineKeepAliveHost.tsx:85,166-174` 每次 `activeKey` 变化直接执行 `budget.hibernate(prevKey)`，并在 JSX 中原样返回 `{children}`！实测连续打开 6 大套件与 4 类预览页，DOM 上的 `data-active-engines` 属性自始至终恒等于 **`"1"`**（子容器数恒为 `1`），每次切页都把 TipTap / Univer / Excalidraw / React Flow 实例彻底卸载再重新挂载初始化。
   - 更致命的 DOM 结构 Bug 位于 `frontend/apps/web/src/app/(workspace)/layout.tsx:210-228`：
     ```tsx
     {sidebarCollapsed ? (
       <div className="flex-1 min-w-0 h-full overflow-hidden">
         <WorkspaceTabAndSplitHost>{children}</WorkspaceTabAndSplitHost>
       </div>
     ) : (
       <ResizablePanelGroup direction="horizontal" ...>
         ...
         <ResizablePanel ...>
           <WorkspaceTabAndSplitHost>{children}</WorkspaceTabAndSplitHost>
         </ResizablePanel>
       </ResizablePanelGroup>
     )}
     ```
     当用户点击折叠侧栏按钮或按快捷键 **`Ctrl+B`** 时，React 根节点从 `ResizablePanelGroup` 切换为 `div`，导致子树下的 `WorkspaceTabAndSplitHost` 及当前正在编辑的套件组件**整棵树卸载重挂载**——未保存的输入态、选区、撤销历史与协同连接瞬间灰飞烟灭！

---

## 二、实测 DOM 几何包围盒取证：五层顶栏吃掉 50.8%~74.6% 屏幕，全套画布纵向/横向溢出

我们在 `1440×900` 标准桌面视口下，通过 `getBoundingClientRect()` 对全部 6 大旗舰套件、分屏模式、滚动状态与预览器采集了精确到像素的包围盒数据（固定左侧 `AppRail 52px + 空间目录树 282px = 334px`，右侧工作区可用总高度 `900px`）。

### 2.1 云文档（Cloud Doc）五层顶栏叠床架屋：分屏下正文仅剩底部 `229px`！

- **对照总契约卷 01 & 卷 03 铁律**：云文档禁止顶部常驻格式工具栏，壳层顶栏须极简收敛，把纵向空间完整让渡给封面氛围带与正文画布。
- **单栏实测坐标（`10_clouddoc`，节点 `01a2b3d3-4fee-7c49-95c6-182684d01ea5`）**：
  1. `WorkspaceTabStrip`：`[x=334, y=0, w=1106, h=40]`
  2. `NodeCollaborationShell` 顶栏（含裸 `.md` 文件名、枚举徽标、两排动作按钮）：`[x=334, y=40, w=1091, h=107]`
  3. `DocumentMetadataBar`（创建人/修改时间/字数统计横条）：`[x=334, y=147, w=1091, h=54]`
  4. `CloudDocStickyBar`（`阅读|编辑|建议` + `可视化|分屏|Markdown` + `开启实时协同` + `保存`）：`[x=334, y=201, w=1091, h=51]`
  5. `PageHeaderBar`（封面氛围区 + 图标 + 大标题）：`h = 205px`（`y = 252 → 457`）
  - **结果**：`.ProseMirror` 正文第一行直到 **`y = 457px`** 才开始渲染！**首屏 `50.8%` 的纵向像素全部被顶栏与头部吞噬**。
- **左右分屏实测坐标（`23_split_view_dual_pane`，单栏宽度收缩至 `535px`）**：
  - 由于顶栏塞满零碎按钮且无响应式折叠，分屏下 `NodeCollaborationShell` 顶栏折行膨胀至 **`h = 163px`**（`[334, 40, 535, 163]`），`CloudDocStickyBar` 折行膨胀至 **`h = 91px`**（`[334, 257, 535, 91]`）！
  - **结果**：`.ProseMirror` 正文起点被一路挤压到 **`y = 671px`**（`[422, 671, 415, 468]`）——**整块 `900px` 屏幕被吃掉 `74.6%`，用户只能透过底部 `229px` 高的狭缝看文档**！

### 2.2 三重嵌套 `overflow-y-auto` 导致 Sticky 顶栏彻底失效

- **源码嵌套链**：
  1. 外层 `SplitWorkspaceContainer.tsx:147`（`[data-testid="workspace-primary-pane"]`）：设置 `overflow-y-auto`（实测 `clientHeight = 860, scrollHeight = 1214`）；
  2. 中层 `(workspace)/layout.tsx:224`（`<main className="h-full overflow-y-auto">`）；
  3. 内层 `NodeCollaborationShell.tsx:463,763`：外包 `min-h-[calc(100dvh-3.5rem)]` 撑破父容器高度，内部再套一层 `overflow-y-auto`。
- **实测滚动崩溃（`20_clouddoc_scrolled_headers`）**：当外层 `workspace-primary-pane` 向下滚动 `260px` 时，由于实际发生滚动的是最外层容器而非 `sticky` 元素的直接滚动祖先，`NodeCollaborationShell` 的 `sticky top-0` 顶栏直接滑出屏幕至 **`y = -220px`**，`CloudDocStickyBar` 滑出屏幕至 **`y = -59px`**，固定顶栏完全失灵！

### 2.3 全屏应用套件与预览器集体溢出 `900px` 视口底边（底部工具栏/Sheet 标签被切掉）

`NodeCollaborationShell` 不区分“长文档流”与“全屏一屏化画布应用（电子表格 / 多维表 / 白板 / 思维笔记 / PDF & Office 预览）”，一律强行在上方叠加 `107px` 协作大顶栏 + **`54px` Wiki 专属 `DocumentMetadataBar`**（合计连同页签栏占去 `201px~250px`），而下方画布又按固定视口高度计算（如 `calc(100dvh - ...)` 未扣除真实顶栏高度），导致**所有全屏套件集体冲破 `y = 900px` 视口下沿**：

| 实测场景 | 核心画布包围盒 `[x, y, w, h]` | 实际底边 `bottom`（视口上限 `900px`） | 致命视觉破坏后果 |
|---|---|---|---|
| **多维表格 Bitable** (`11_bitable`) | `[334, 201, 1091, 844]` | **`1045px`（溢出 `+145px`）** | 底部统计栏被截断；表格无横向裁剪容器，**`"新增字段"` 按钮直接飞到屏幕外 `x = 3401px`**（`[3401, 358, 44, 35]`），撑出整页巨型横向滚动条！ |
| **Univer 电子表格** (`12_sheet`) | `[334, 250, 1091, 795]` | **`1045px`（溢出 `+145px`）** | Univer 底部 Sheet 工作表切换栏被挤出视口外看不见；内部 Canvas 尺寸计算异常，出现 `[522, 326, 883, 27]` 扁条与 `[-666, -646, 0, 0]` 坍缩画布。 |
| **Excalidraw 白板** (`14_whiteboard`) | `[335, 247, 1089, 709]` | **`956px`（溢出 `+56px`）** | 白板上方居然挂着“字数统计/阅读时长”的 Wiki 元数据栏，底部缩放与撤销浮岛被裁切。 |
| **思维笔记 MindNotes** (`15_mindnote`) | `[334, 201, 1091, 756]` | **`957px`（溢出 `+57px`）** | 脑图与大纲双栏底部控制区溢出首屏，右下角裸露未翻译 `"Mini Map"` 与官方归属链接。 |
| **DOCX 受控预览** (`16_preview_docx`) | 预览主容器 | **`1050px`（溢出 `+150px`）** | 双重滚动条套娃，翻页控制错位。 |
| **XLSX 受控预览** (`17_preview_xlsx`) | 预览主容器 | **`951px`（溢出 `+51px`）** | 底部 Sheet 标签被遮挡。 |
| **PDF 受控预览** (`19_preview_pdf`) | 预览主容器 + 内部 `<canvas>` | **`998px`（溢出 `+98px`）** | 内部 PDF 渲染 `<canvas>` 首次挂载实测尺寸坍缩为 **`0×0`**。 |

---

## 三、全站高频 UI 破损、脏字符串与管理后台视觉缺陷清单

1. **多页签栏溢出按钮徽标逻辑写反 / 常驻误报**（`WorkspaceTabStrip.tsx:728-741`）：
   - 即使当前仅打开 **2 个页签**、页签栏右侧空余 `700px+`（`hasOverflow === false`），右侧下拉按钮仍常驻渲染数字徽标 `2`，误导用户以为有 2 个被隐藏的溢出页签。
2. **文件内部扩展名与小写枚举值直接裸露给终端用户**：
   - `NodeCollaborationShell.tsx:554,565` 与目录树、面包屑、页签栏直接展示 `.md`、`.kbase`、`.ksheet`、`.kform`、`.kboard`、`.kmind` 物理后缀，并在标题旁渲染未本地化的小写原始枚举 Badge：`doc`、`bitable`、`sheet`、`form`、`whiteboard`、`mindnote`、`office-word`、`office-sheet`。
3. **工作台首页最近动态脏拼接**（`WorkbenchHomeView`）：
   - 实测首页活动流渲染出：`"小林 (Super Admin) Update 2026-研发算力预算核算表.ksheet 2026-研发算力预算核算表.ksheet"`——英文原始动作枚举 `Update` 未做国际化映射，且目标文件名被重复拼接了两次。
4. **管理控制台（`http://localhost:5274`）图表坍缩与开发调试器泄漏**：
   - 打开 Console 首页 `/` 立即在控制台刷出 **6 条 Recharts 报错**：`The width(-1) and height(-1) of chart should be greater than 0`（隐藏 Tab 或未定高 Grid 子项内直接挂载 `ResponsiveContainer` 且无 `min-w-0` / 尺寸守卫）；
   - `/rbac` 权限矩阵页直接把后端原始权限 Key（`admin.diagnostics.read`、`admin.diagnostics.logs.level`、`admin.diagnostics.exec`）当展示文案渲染；
   - 全站 19 个路由右下角常驻裸露 **`TanStack Router` Devtools 悬浮按钮**（连 `/sign-in` 登录页都不例外）。

---

## 四、给 Antigravity（反重力）的根治修复清单

1. **重构单一确定性壳层布局与真 `Cap = 3` 引擎 DOM 保活池**：
   - 修复 `(workspace)/layout.tsx`：无论侧栏展开或 `Ctrl+B` 折叠，`WorkspaceTabAndSplitHost` 在 React Fiber 树中的父节点层级与 `key` 必须 **100% 恒定**（仅通过 CSS 宽度 / Panel `collapse()` 动画收起侧栏，严禁条件切换父容器类型）。
   - 重写 `EngineKeepAliveHost.tsx`：在客户端维护最多 `3` 个存活套件实例的 Map，非激活页签使用 `hidden` / `visibility: hidden; pointer-events: none; position: absolute` 冻结保活并暂停高频观察器，超出 `Cap = 3` 按 LRU 淘汰并快照滚动位置，确保页签来回切换 `< 16ms` 瞬时呈现、零 `ERR_ABORTED`。
   - 为 `(workspace)` 关键路由段补齐轻量骨架 `loading.tsx`，并在 `AppRail` 与 `WorkspaceTabStrip` 加入 `optimisticPath` 即时按压高亮；侧栏深层目录树 `<Link>` 默认设置 `prefetch={false}`（悬停 `onPointerEnter` 时再按需预取），将节点详情的散装请求收敛为单次聚合 Bootstrap 或 `AbortController` 受控取消。
2. **彻底拍平五层顶栏与三重嵌套滚动**：
   - **全局严格单一滚动宿主**：`<main>` 与 `SplitWorkspaceContainer` 设为 `overflow-hidden flex flex-col h-full`；**云文档/表单设计器**由唯一文档画布滚动容器承载纵向滚动；**Bitable / Univer 表格 / Excalidraw 白板 / 思维笔记 / PDF & Office 预览器**走 `flex-1 min-h-0 overflow-hidden` 一屏化全画布契约，**严禁渲染 Wiki 专属 `DocumentMetadataBar`**，保证 `bottom === 900px` 零视口溢出、底部 Sheet 标签栏完整可见。
   - **云文档回归 `2026-12-25` 零顶栏范式**：合并 `NodeCollaborationShell` 顶栏与页签面包屑为单行 `44px` 极窄无框顶栏（分屏下自动收纳次要动作至 `⋯` 菜单，严禁折行撑高到 `163px`），移除 `CloudDocStickyBar` 顶栏，将正文首行起点从 `y = 457px / 671px` 拉回黄金首屏区（`y <= 240px`），并为 Bitable 表格主画布补齐 `min-w-0 overflow-x-auto` 容器约束，消灭 `x = 3401px` 横向越界。
3. **清理全部 UI 脏数据与后台告警**：
   - 统一剥离面向用户展示时的 `.md`/`.kbase`/`.ksheet` 内部虚拟扩展名，替换小写枚举徽标为多语种语义标签，修复首页动态流重复文件名与英文 `Update`，修正 `WorkspaceTabStrip` 仅在 `overflowTabs.length > 0` 时显示溢出计数，修复 Console Recharts 容器高度守卫与生产构建 Devtools 剥离。
