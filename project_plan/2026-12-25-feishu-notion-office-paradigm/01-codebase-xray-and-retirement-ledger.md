# 卷 01：全仓实证病灶 X 光审计与旧遗产清退台账

[← 返回总契约](README.md) · [下一卷：`dokidoki` 设计系统迁入与多页签分屏壳层 →](02-dokidoki-design-system-and-workspace-shell.md)

对 `web/`、`backend/`、`console/`、`desktop-win/` 与 `cli/` 现行源码树的穿透核查表明，仓库虽然已经铺设了云文档、多维表格、Univer 电子表格、Excalidraw 白板、思维导图、任务与日历的初期骨架，但内部普遍存在**半成品占位逻辑、新旧非亚克力 UI 混拼、多处硬编码英文泄漏、重型协同焦点销毁及跨端生命周期断层**。本卷将全部实证病灶一次摊开建档，在工程侧主动根治，不留给使用者充当人工找茬员。

## 一、在线办公与协作套件实证病灶台账

### 1. 云文档编辑器、工具栏与互动审阅断层

| 真实源码定位 | 实证病灶与违和现象 | 根治目标（详见卷 03） |
|---|---|---|
| `web/src/features/editor/markdown/SlashCommandMenu.tsx` | `/columns`、`/poll`、`/synced`、`/bitable-embed`、`/whiteboard` 直接往所见即所得画布插入 `:::columns`、`:::poll` 等裸文本段落；`/mention` 直接插入字面量 `@[Name](user:accountId)` 而未唤起成员拾取器；`/bookmark` 硬编码插入 `https://example.com` 且误绑 `wysiwygSlash.linkDocument` 词条。 | 全部升级为真实 ProseMirror 交互式 `NodeView` 与亚克力拾取浮层，彻底废除向画布倾倒裸指令文本。 |
| `web/src/features/editor/MarkdownToolbar.tsx`（33.2 KB）与 `markdown/WysiwygFormatToolbar.tsx`（27.6 KB） | 两套近 61 KB 的旧灰底实线框工具栏并存，概念重复；文档仍要求「先只读预览 → 点编辑 → 点保存」的老式网盘流程。 | 物理删除两套旧工具栏；升级为「打开即直编三态 + `dokidoki` 镜面亚克力划词浮岛 + 可选钉住顶部紧凑亚克力格式栏」。 |
| `web/src/features/editor/markdown/SelectionBubbleMenu.tsx` | 缺失文字颜色与背景多色调色盘、下划线、对齐切换、划词直接发起评论、划词直接提修订建议、链接原位修改/解除浮层与行内 AI 润色入口。 | 基于 `dokidoki` `AcrylicSurface` 重构划词浮岛，补齐 10 色 OKLCH 字色/底色盘与评论/修订/AI 一键联动。 |
| `web/src/features/editor/markdown/BlockHandleOverlay.tsx` | `resolveTopLevelBlocks` 仅遍历 `doc.forEach` 顶层子节点，进入分栏、折叠块、Callout、引用或列表内部后块手柄彻底消失；无块背景色、无复制块深链（`#blockId`）、无块级评论。 | 改为基于指针坐标与 ProseMirror `$pos` 深度解析的全嵌套块手柄，配齐块色彩、深链、评论、类型全矩阵互转与跨栏拖拽指示线。 |
| `web/src/features/interactions/TrackChangesSuggestionsPanel.tsx` 与 `RichWorkspaceBlocksExtension.ts` | `SuggestionInsertMark` 与 `SuggestionDeleteMark` 仅注册了空壳标签未接编辑事务，侧栏竟要求用户自己手填两段 `<Textarea>`（原文引用与建议文本），且撤回按钮硬编码英文 `Withdraw`。 | 接通 ProseMirror `Suggesting` 事务拦截器，在正文实时渲染红删绿增行内修订标记，与右侧审阅面板双向定位、一键采纳或拒绝。 |
| `web/src/features/workspace/DocumentView.tsx`（77.1 KB） | 阅读、双模切换、签出锁、Yjs 句柄、审批、大纲与导出揉成 2477 行单体组件；页头添加封面/图标依赖 YAML Frontmatter 属性卡而非 Notion/飞书原位悬浮头图交互。 | 拆解为职责单一的云文档舞台模块，落地页头原位图标/封面（配 `CoverAtmosphereScope` 局部柔光与拖拽取景）与结构化 Block AST 真源。 |

### 2. 在线表单、三层表格、白板与思维笔记断层

| 真实源码定位 | 实证病灶与违和现象 | 根治目标（详见卷 04、卷 05、卷 06） |
|---|---|---|
| `web/src/features/bitable/BitableFormView.tsx` | 无独立「新建表单」资产入口；无可视化表单设计器、无分节分页、无条件显隐跳题、无测评计分、无提交限制与统计图表；除 `checkbox` 与 `single_select` 外，多选、人员、附件、评分、日期时间等全部退化为单行 `<Input type="text">`，且裸调 `navigator.clipboard.writeText` 在非 HTTPS 环境易抛错。 | 新建独立扩展叶 `domains/library/forms` 与三栏亚克力表单工作台（设计 / 投放权限 / 统计明细），配齐 18 类专用表单控件与受控访客附件上传。 |
| `web/src/features/bitable/BitableGridView.tsx` 与 `BitableWorkspaceView.tsx` | 缺失飞书多维表核心视图控制栏（无多条件筛选器、多列排序、分组、列显隐冻结、行高档位与底部汇总统计栏）；无键盘方向键焦点网格与框选批量粘贴；`multi_select` 将全部未选选项以虚线胶囊平铺进每一行单元格造成严重视觉污染。 | 落地完整视图控制栏、服务端视图查询引擎、`@tanstack/react-virtual` 万行虚拟化、21 类精细单元格浮层控件与电子表级键盘选区复制粘贴。 |
| `web/src/features/sheets/OnlineSpreadsheetView.tsx` | 硬编码 `LocaleType.EN_US` 仅加载英文词包；无深色主题同步；无自动保存需手动点 Save；Yjs 协同在每次命令执行后将整本 JSON 塞入单键并在远端调用 `createWorkbook(parsed)` 重建实例，直接摧毁正在输入的单元格焦点与中文输入法组词；CSV 仅导出首个工作表且无 `.xlsx` 双向互转。 | 动态挂载 Univer 五语种词包与明暗主题桥，升级为基于 Mutation Command 的增量 Yjs 协同与协作者彩色选区感知，补齐静默自动保存与全工作簿 `.xlsx/.csv` 双向导入导出。 |
| `web/src/features/whiteboard/ExcalidrawBoardView.tsx` 与 `FolderView.tsx` | `FolderView` 的 `createKind` 根本没有白板新建入口；Excalidraw 未传五语种 `langCode` 与暗色 `theme`；顶栏硬编码 `Live Yjs`；图片未转存后端 CAS；协同采用整数组 `elementsJson` 全量覆写。 | 接入空间树一键新建与文档 `/board` 内嵌，联动五语种与明暗主题，图片自动落盘 CAS，升级为按元素 ID 分片的 `Y.Map` 增量协同与自动保存。 |
| `web/src/features/preview/MindNotesView.tsx` | 仅在文档预览态把 Markdown `#` 标题只读渲染为 `markmap` 或 `xyflow` 静态图，硬编码 `Markmap / Node Graph / Fit`，无法新建或原位增删改节点。 | 升级为一等公民「双向可编辑思维笔记（`.kmind`）」，支持层级大纲 ↔ 思维导图实时双向编辑、`Tab/Enter` 极速建节点、拖拽改父级与多人 Yjs 协同。 |
| `web/src/features/preview/{OfficeDocumentViewer,SpreadsheetPreviewViewer,PresentationSlideViewer,DocxNativeViewer}.tsx` | 与新一代 `@silurus/ooxml` 单核高保真预览器（`Word/Excel/SlideCanvasViewer`）多代并存，增加近 85 KB 重复维护成本。 | 统一收敛至 `@silurus/ooxml` WASM 单核全视口阅读舞台 + 高密 DLP 服务端光栅化安全路径，物理清退旧重复预览组件。 |

### 3. 全仓非亚克力旧 UI、裸英文泄漏与跨端契约漂移台账

| 类别 | 源码实证位置 | 缺陷详情 |
|---|---|---|
| **旧 UI 遗产** | `web/src/components/ui/*`、`web/src/index.css`（118.4 KB）、`web/components.json`、`desktop-win/frontend/src/` | `web/` 与 `desktop-win/frontend/` 仍在使用早期 `leafwiki` + `shadcn/Radix` 实线灰框组件，与 `dokidoki` 净白无框双层光学亚克力体系严重割裂。 |
| **裸英文硬编码** | `Sidebar.tsx`（`'Calendar'`、`'AI & MCP'`）、`CalendarView.tsx`（`'Calendar ·'`、`'Today'`、`Sun..Sat`）、`BitableTimelineCalendarViews.tsx`（`'Timeline'`、`'Add a Date column...'`、`'Today'`、`Sun..Sat`、`'+N more'`）、`TasksCenterView.tsx`（`'Normal'`）、`TrackChangesSuggestionsPanel.tsx`（`'Withdraw'`）、`ExcalidrawBoardView.tsx`（`'Live Yjs'`）、`MindNotesView.tsx`（`'Markmap'`、`'Node Graph'`、`'Fit'`）、`TemplateCenterView.tsx`（仅 `En/Zh` 双字段且缺繁/日/韩，英文 Toast） | 破坏五语种（`en / zh-Hans / zh-Hant / ja / ko`）一致性，且目前 `localesParity.test.ts` 仅校验 JSON 键集相等，未扫描 `.tsx` 组件树中的未翻译裸英文字符串。 |
| **机器契约失配** | `backend/extensions/domains/library/bitable/openapi.yaml` vs `api/types.go`；`web/src/lib/api/types.ts`（26.1 KB）；`console/src/lib/admin-api.ts`（175.5 KB） | `bitable/openapi.yaml` 视图 `type` 枚举仅声明 4 项（漏掉 `timeline/calendar/gallery/list`），字段枚举未锁死 21 项；前后台手写影子 DTO 极易在扩展字段时静默失步。 |
| **节点生命周期断层** | `backend/extensions/domains/library/spaces/internal/store/{mutations,sync_engine,workspace_feishu}.go` | 复制 `.kbase` 节点时仅复制了 `spaces` 壳节点，未深拷贝 `bitable_*` 表结构与记录；删除/彻底清除节点时缺少统一被动生命周期钩子级联回收子域表数据；空间流式 ZIP 导出遇到空 Blob 云原生节点缺可读快照序列化；新增 `.kdoc / .kform / .kmind` 尚未接入 `canHostChildNodes` 与 `desktop-win` `.kanri.url` 云指针列表。 |

## 二、绑定波次的历史遗产物理清退台账（Retirement Ledger）

所有被新架构接管的旧文件均在对应波次验收通过的**同一次提交内物理删除**，严禁新旧两套组件或两套 DTO 并存：

| 执行波次 | 物理删除或彻底拆解清退的存量路径 | 接管职责的新权威路径 |
|---|---|---|
| **Wave 1** | `web/src/components/ui/{accordion,alert-dialog,avatar,button,checkbox,dialog,dropdown-menu,input,label,progress,select,sonner,switch,tabs,textarea,tooltip}.tsx`、`web/src/index.css`（118 KB）、`web/components.json`、`web/LICENSE.upstream`、`web/src/lib/api/types.ts`（26 KB 手写影子 DTO）、`web/src/locales/*/kanri.json`（488 KB 单体大词包） | `web/packages/{design-system,host-ports,i18n,contracts-sdk}`（整建制迁自 `project-dokidoki/frontend`）及各业务域 `locales/{en,zh-Hans,zh-Hant,ja,ko}.json` |
| **Wave 2** | `web/src/layout/AppLayout.tsx` 旧单画布壳层、`FolderView.tsx`（85 KB 网盘混合巨型视图）中的后缀弹窗新建逻辑 | `web/packages/app-shell`（弹性多页签工作条 + 左右无级分屏 + 亚克力 Side Peek + 纯云空间去后缀页面树）与独立 `domains/drive` 云盘附件区 |
| **Wave 3** | `web/src/features/editor/{MarkdownToolbar.tsx,markdown/WysiwygFormatToolbar.tsx}`（61 KB 双工具栏）、`DocumentView.tsx`（77 KB 单体文件）、`SlashCommandMenu.tsx` 内全部 `:::directive` 裸文本插入分支、`TrackChangesSuggestionsPanel.tsx` 手填原文引用表单 | `web/packages/domains/cloud-docs`（Block AST + Yjs 真源、三态直编外壳、镜面亚克力气泡岛、全嵌套块手柄、真组件 `/` 面板、正文红绿修订与受保护标签 Markdown 抽屉） |
| **Wave 4** | `web/src/features/bitable/BitableFormView.tsx` 中简陋的裸 `<Input>` 降级渲染与 `PublicBitableFormPage` 旧壳 | 后端 `backend/extensions/domains/library/forms` 自治叶 + 前端 `web/packages/domains/forms-studio` 三栏亚克力表单工作台（多维表表单视图同步复用其 18 类精致表单控件集） |
| **Wave 6** | `web/src/features/preview/{OfficeDocumentViewer,SpreadsheetPreviewViewer,PresentationSlideViewer,DocxNativeViewer}.tsx` 旧重复预览层、`MindNotesView.tsx` 只读投影组件 | `web/packages/domains/office-preview`（`@silurus/ooxml` 单核阅读器）、`web/packages/domains/{whiteboard,mindnotes}` 可编辑协同套件 |
| **Wave 7** | `desktop-win/frontend/src/` 内非亚克力裸样式控件；`console/src/lib/admin-api.ts` 中与 `api-generated.d.ts` 重复的手写影子类型定义 | `desktop-win/frontend` 共享 `dokidoki` 轻量亚克力原语层；`console/` 基于 `api-generated.d.ts` 的强类型派生调用层 |
