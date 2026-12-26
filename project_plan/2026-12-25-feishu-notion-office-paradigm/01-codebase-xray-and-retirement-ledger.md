# 卷 01：现行源码 X 光穿透审计与旧遗产物理清退台账

[← 返回总契约](README.md) · [下一卷：根级 `frontend/` Monorepo、Node SSR 与双窗桌面端 →](02-dokidoki-monorepo-ssr-and-dual-window-desktop.md)

对当前仓库 `HEAD`（`v0.1.0-rc.35`）与同盘姊妹仓 `project-dokidoki/frontend` 的逐文件源码核查表明：尽管后端已落地节点生命周期槽与独立表单扩展叶初稿，但**前端侧尚未真正进入 `dokidoki` 架构——现行 `web/` 仅用一层兼容垫片包裹了约 150 个旧平铺业务文件，新建的领域包在业务路由中 0 处挂载，`desktop-win/frontend/` 仍完全停留在游离的 Radix 旧栈，各办公套件的核心交互断层均原封未动**。本卷将全部实证病灶与历史遗产物理删除路径完整锁定。

## 现行前端伪迁移与架构失真审计

| 实证定位 | 当前 `HEAD` 客观事实与病灶 | 根治裁定 |
|---|---|---|
| `web/packages/design-system/src/primitives/office/CompoundPrimitives.tsx`（874 行）与 `kanri-bridge.css` | 为规避重写旧页面，在 `design-system` 旁额外拼凑了一套模仿旧 `shadcn/Radix` 参数签名的兼容包装层（仍残留硬描边、居中 `Loader2` 旋转覆盖、单层白板弹窗与 `sonner` 外部通知），架空了 `dokidoki` 原生的 `AlertModal` 双层托盘视线阶梯、非遮挡双波流光按钮、`AsyncStage` 同相骨架接棒与 `O(1)` 染光水波纹。 | **整包物理清退**。业务层 100% 直接使用纯净 `@kanri/design-system`（迁自 `@dokidoki/design-system`）原语，严禁保留任何 `shadcn` 兼容桥。 |
| `web/src/features/*`（约 150 个文件）、`web/src/App.tsx`、`web/src/layout/AppLayout.tsx` | 应用根部仍运行在旧 `react-router` 单体客户端路由与 `leafwiki` 时期遗留的 `.app-layout__*` / `.sidebar__*` 布局样式之上，未迁移至 `project-dokidoki` 的 `apps/web`（TanStack Start + Nitro Node SSR）+ `packages/domains/*` 自治业务域结构。 | 建立根级 `frontend/` Monorepo，将全部业务能力重塑进 `frontend/packages/domains/*`，**整目录物理退役旧 `web/`**。 |
| `web/packages/domains/{cloud-docs,forms-studio,mindnotes}` | 在 `web/src/**` 中检索引用数为 **`0`（纯死代码孤岛）**：`App.tsx` 的 `/form/:token` 仍指向旧 `PublicBitableFormPage`；`NodeWorkspaceView.tsx` 甚至没有 `.kform` 与 `.kmind` 的路由分支；`cloud-docs` 内部仍包含已被产品否决的顶部 `PinnableFormatBar.tsx`。 | 删除死代码桩与 `PinnableFormatBar.tsx`，在 `frontend/packages/domains/*` 中完整实装并真实接入 `apps/web` 与 `apps/desktop-win` 路由树。 |
| `desktop-win/frontend/`（`package.json` + `src/App.tsx`） | 独立于 Monorepo 之外，仍依赖 `@radix-ui/react-{checkbox,dialog,switch,tabs}`、`sonner` 与硬编码 `bg-slate-50 / text-blue-600 / border-slate-200`，仅在 Wails 中打开 460×680 单一托盘弹窗（`wails_app.go`），不具备桌面主工作台窗口与离线建档能力。 | **物理退役 `desktop-win/frontend/` 独立源码树**；在 `frontend/apps/desktop-win` 构建双窗（主工作台大窗口 + 托盘同步小浮窗）静态 SPA，编译产物定向输出至 `desktop-win/internal/webui/dist` 供 Go `//go:embed` 零 CGO 静态嵌入。 |
| `web/tests/arch/i18n-and-no-raw-literals.test.ts` | 第 67 行仅调用 `scanDir(path.join(WEB_ROOT, 'packages'))`，**刻意漏扫了存放 99% 业务界面的 `web/src` 目录**，且仅硬编码匹配 5 条正则；同时 `locales/*/domains/{forms,mindnotes,whiteboard,calendar}.json` 各自仅有 3 行占位词条。 | 升级为基于 TypeScript AST 的全代码树（`packages/*` + `apps/*`）JSX 可见文本、属性与通知字面量扫描门禁，零白名单豁免。 |

## 六大办公套件与后端契约现存病灶台账

### 1. 云文档、工具栏与协同审阅

| 现存源码位置 | 实证缺陷 | 目标重构规格（见卷 03） |
|---|---|---|
| `web/src/features/editor/MarkdownToolbar.tsx`（33 KB）与 `markdown/WysiwygFormatToolbar.tsx`（28 KB） | 两套共 61 KB 的传统顶部灰框工具栏并存，违背纯 Notion 极简无顶栏画布体验。 | **彻底删除全部顶部格式工具栏**；100% 收敛至镜面亚克力划词浮岛、全深度跨栏块手柄、块微浮条与真组件 `/` 斜杠面板。 |
| `web/src/features/editor/markdown/SlashCommandMenu.tsx` | `/columns`、`/poll`、`/synced`、`/bitable-embed`、`/whiteboard` 直接向正文插入 `:::columns`、`:::poll` 等裸文本字符串；`/mention` 插入字面量 `@[Name](user:accountId)`；`/bookmark` 硬编码插入 `https://example.com` 且绑错词条键。 | 全部重做为真实可交互的 ProseMirror React `NodeView` 与亚克力检索拾取浮层，彻底杜绝向画布倾倒指令源码。 |
| `web/src/features/editor/markdown/BlockHandleOverlay.tsx` | 仅遍历 `doc.forEach` 顶层节点，进入分栏、折叠块、Callout 或列表内部后块手柄完全失效；不支持拖拽至块左右侧边缘自动合成多栏。 | 基于指针几何与 `$pos` 深度解析实现全嵌套块手柄，支持拖至块左右边缘亮起樱花粉磁吸线自动并排分栏，配齐 10 色块底色、复制 `#blockId` 深链与转同步块。 |
| `web/src/features/interactions/TrackChangesSuggestionsPanel.tsx` | 要求用户在侧栏手填两段 `<Textarea>`（原文引用与建议文本），正文内无红删绿增实时修订拦截。 | 接入 ProseMirror `Suggesting` 事务拦截器，正文原位生成红删绿增行内修订标记，与防碰撞页边评论轨双向锚定、一键采纳或拒绝。 |
| `web/src/features/workspace/DocumentView.tsx`（2477 行） | 单体巨型组件揉杂阅读、双模切换、签出锁与审批弹窗；常规协作与制度管控一刀切，且头图图标/封面依赖 YAML Frontmatter 卡片。 | 拆解为纯净 `domains/cloud-docs` 舞台：页头原位悬浮添加图标/封面（配 `CoverAtmosphereScope`），落地「常规空间 `0ms` 直编 × 受控制度空间显式签出发布」双轨状态机与一键「▶ 演示模式」。 |

### 2. 独立表单、三层表格、白板、思维笔记与 AI 工作台

| 现存源码位置 | 实证缺陷 | 目标重构规格（见卷 04、卷 05、卷 06） |
|---|---|---|
| `backend/extensions/domains/library/forms` 与 `BitableFormView.tsx` | 后端 `forms` 混入了未要求的 `quiz_exam`、`weighted_assessment`、`ScoringConfig` 标准答案判分与主观题阅卷端点；前端尚未建立独立表单工作台，`/form/:token` 仍走旧多维表简陋表单（多选/人员/附件/评分全退化为单行 `<Input type="text">`）且无 Node SSR。 | 后端 `forms` 执行概念减法**净除考试判分与主观阅卷字段/路由**，专注高颜值 `survey / intake`；前端落地三栏亚克力表单工作台、共源 18 类精致控件与 `/form/:token` TanStack Start 原生 SSR 填报页。 |
| `backend/extensions/domains/library/bitable` 与 `BitableGridView.tsx` | `bitable` 记录仅为平面键值字典，点开记录无 Notion 式富文档正文画布；前端缺筛选/排序/分组/冻结/行高/底部汇总控制栏，缺万行虚拟化与键盘选区复制粘贴，`multi_select` 把未选选项全平铺为虚线胶囊，`BitableTimelineCalendarViews.tsx` 残留大量裸英文。 | 扩展 `bitable` 记录挂载独立 Yjs 协同富文档房间（`Side Peek` 上结构化属性 + 下完整云文档正文）；落地服务端视图查询引擎、亚克力视图控制栏、21 类精细浮层单元格、万行双向虚拟滚动与 Excel 级选区粘贴。 |
| `web/src/features/sheets/OnlineSpreadsheetView.tsx` | 硬编码 `LocaleType.EN_US` 仅英文界面；无暗色模式同步；需手动点 Save；远端协同回调执行 `createWorkbook(parsed)` 整表销毁重建，直接打断输入焦点与中文输入法组词；无多工作表 `.xlsx` 双向互转。 | 动态按需加载 Univer 五语种词包与明暗主题桥，重构为基于 Mutation Command 的增量 Yjs 协同 + 协作者彩色选区框，补齐静默自动保存与全工作簿 `.xlsx/.csv` 无损导入导出。 |
| `web/src/features/whiteboard/ExcalidrawBoardView.tsx` 与 `MindNotesView.tsx` | 空间新建菜单无白板与思维笔记入口；白板拖入图片未转存 CAS 且整数组覆写协同；`MindNotesView.tsx` 仅为 Markdown 标题只读静态投影。 | 白板打通空间新建与文档 `/board` 内嵌、CAS 图片去重落盘、按元素 ID `Y.Map` 增量协同；思维笔记重塑为 `MindNoteStudio`（子弹大纲 ↔ 导图 ↔ 同屏双联实时 Yjs 互编），二者均内置一键「▶ 演示模式 & Follow Me」。 |
| `web/src/features/ai/WorkspaceAgentView.tsx` 与 `Sidebar.tsx` | 导航硬编码 `'AI & MCP'`，组件内硬编码 `'Claude / Cursor MCP Agent'`，直接裸拼 JSON 文本框且未配置模型时报错生硬。 | 在左侧窄胶囊应用轨打造五语种常驻一级「AI 助手 & Agent」亚克力工作台（跨空间权限感知对话、`#blockId` 快览溯源、可视化 MCP 连接卡片、未配模型精致引导空状态）并打通行内流式 AI。 |
| `web/src/features/preview/{OfficeDocumentViewer,SpreadsheetPreviewViewer,PresentationSlideViewer,DocxNativeViewer}.tsx` | 与 `@silurus/ooxml` 单核 WASM 预览器（`Word/Excel/SlideCanvasViewer`）重复并存；`console/src/lib/admin-api.ts`（175 KB）存在大量手写影子 DTO 且缺 `/api/v1/admin/forms` 治理界面。 | 收敛至 `@silurus/ooxml` 单核阅读与全屏放映舞台并物理删除 4 套旧预览器；`console/` 清退重复影子类型并补齐跨空间表单与云原生套件治理。 |

## 绑定波次的物理清退台账（Retirement Ledger）

每一波次合流提交内，新模块验收变绿与旧遗产物理删除原子同步完成，不留双轨并存过渡壳：

| 波次 | 物理删除的旧目录、文件或冗余契约 | 接管职责的新权威路径 |
|---|---|---|
| **Wave 0** | `backend/extensions/domains/library/forms` 中的 `quiz_exam`、`weighted_assessment`、`ScoringConfig`、`QuizResult` 及 `PATCH .../submissions/{submissionId}/score` 考试阅卷代码与 OpenAPI 定义 | 概念减法后的纯净 `domains/library/forms`（`survey \| intake`）+ `bitable` 记录富文档房间契约 + `spaces` Local-First 离线 UUIDv7 建树对账契约 |
| **Wave 1** | **整目录退役根级 `web/`**（含 `CompoundPrimitives.tsx`、`kanri-bridge.css`、`web/src/features/*` 150+ 旧文件、`web/packages/*` 半成品桩）及 `deploy/web/Dockerfile` 旧纯静态 Nginx 模板 | **根级 `frontend/` 统一 `dokidoki` Monorepo**（`frontend/apps/{web,desktop-win}` + `frontend/packages/*` + `depcruise/oxlint/AST` 8 项守卫）及 Node 22 Nitro SSR `deploy/web` 容器模板 |
| **Wave 3** | 旧双顶栏工具栏逻辑、任何顶部 `PinnableFormatBar` 组件、全部 `:::directive` 裸文本插入分支与手填原文修订表单 | `frontend/packages/domains/cloud-docs`（纯 Notion 零顶栏画布、镜面亚克力划词浮岛、全深度跨栏块手柄、真组件 `/` 面板、双轨空间签出审批状态机、正文红绿修订） |
| **Wave 6** | 旧 4 套重复 Office 预览组件与只读静态导图投影逻辑 | `frontend/packages/domains/{office-preview,whiteboard,mindnotes,presentation,ai-agent}` |
| **Wave 7** | **整目录退役 `desktop-win/frontend/` 散装 Radix 源码树**；清退 `console/src/lib/admin-api.ts` 中与 `api-generated.d.ts` 重复的手写影子接口定义 | `frontend/apps/desktop-win` 构建产物直出 `desktop-win/internal/webui/dist`（Wails v3 双窗 + Local-First 离线建档）；`console/` 强类型派生调用层与表单治理域 |
