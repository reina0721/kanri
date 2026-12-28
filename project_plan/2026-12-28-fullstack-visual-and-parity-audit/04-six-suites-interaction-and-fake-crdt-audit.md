# 卷 04：六大生产力套件“伪 CRDT 协同”取证与高频交互运行时报错审计

[← 返回审计总纲](README.md) · [上一卷：路由卡死、伪保活与视觉几何崩坏](03-routing-keepalive-scroll-and-visual-ui-defects.md) · [下一卷：前后端 659 接口差距矩阵与反重力执行蓝图](05-backend-to-frontend-parity-matrix-and-antigravity-plan.md)

---

## 一、最隐蔽的架构造假：三大套件“只挂 Yjs 在线头像、不走 Yjs 数据同步”

在走查用户反馈的 **“点击交互一堆错误、功能没对齐飞书 × Notion”** 时，我们发现工作树中的套件代码存在严重的 **“表面协同伪装（Fake CRDT Wiring）”**——界面右上角显示“实时协同已连接”与在线协作者头像，但底层编辑数据根本没有写入 `Y.Doc`！

| 套件 | 源码位置 | Yjs Provider 真实绑定状态 | 实际落盘机制与多人并发后果 | 对照 `2026-12-25` 总契约缺口 |
|---|---|---|---|---|
| **云文档 Cloud Docs** | `features/cloud-docs/components/CloudDocEditorView.tsx:517-573,663-886` | **默认关闭协同**！打开 `.md` 节点默认进入本地 Markdown 字符串 + 手动点 `"保存"` / `"开启实时协同"` 按钮模式 | 保留了总契约明令废除的顶栏 `阅读\|编辑\|建议` 与 `可视化\|分屏\|Markdown` 切换条；受控审批空间（`controlled_checkout_publish`）无 `draft:{nodeId}` 隔离草稿房，也无沉浸演示 `Follow Me` 激光笔 | 违背纯块级 Yjs 单一真源、零顶栏选区浮岛、行内锚点页边评论轨与双轨空间治理契约 |
| **多维表格 Bitable** | `features/tables-sheets/BitableWorkspaceView.tsx:169-188` | **伪协同**：实例化 `new KanriYjsProvider({ mode: 'code' })`，但**仅订阅 `status` 与 `peers` 渲染头像，0 行代码读写 `provider.doc`** | 纯 REST 单元格请求；抽屉内富文本走 `PUT .../records/{id}/doc` 整包覆盖，多人同时编辑同一记录富文本静默互相覆盖 | 缺失“记录即完整云文档 Yjs 子房间”实时协同、缺失公式联动高亮与中文化默认视图种子 |
| **电子表格 Univer Sheet** | `features/tables-sheets/UniverSheetCanvas.tsx:266-285,593-604` | **伪协同 + 幽灵事件**：`KanriYjsProvider` 仅读 `status`/`peers`；第 `595` 行监听 `realtimeClient` 的 `msg.type === 'sheet.command'`，但**全仓前后端没有任何一处发送过 `sheet.command`**！ | 每 `1800ms` 调 `PUT .../content` 整份 Workbook JSON 全量覆盖落盘 + `expectedRevision` 乐观锁；两人同时改不同单元格必弹版本冲突或覆盖丢失 | 违背 Univer Mutation ↔ Yjs 增量协同桥接契约，连跨窗口同步都完全失效 |
| **创意白板 Excalidraw** | `features/forms-board-mind/board/ExcalidrawCanvas.tsx` | **零 Yjs 接入**（连 `KanriYjsProvider` 都未创建） | 整张画布 JSON 定时 `PUT .../content` 全量覆盖；无协作者光标激光笔，多人同画必丢图形 | 缺失总契约卷 05 锁定的按图形 `element.id` 粒度 `Y.Map("boardElements")` + Awareness 实时光标同步 |
| **双向思维笔记 MindNotes** | `features/forms-board-mind/mind/MindNotesStudioView.tsx:182-201` | **伪协同**：同样创建 `KanriYjsProvider({ mode: 'code' })` 仅用来拿 `status`/`peers` 在线人数，**从未读写 `provider.doc`** | 每次节点拖拽或大纲改字均走 `PUT .../content` 全量 JSON 覆盖写 | 缺失 `Y.Map("mindNodes")` 共享大纲/脑图双态增量 CRDT 树与一键沉浸演示联动 |
| **独立表单工作台 Forms** | `features/forms-board-mind/forms/FormsStudioView.tsx` | REST Schema 保存（符合表单定义模型，但外部分享/内嵌与多语种硬编码残缺） | 模板库硬编码 `isZh ? 中文 : 英文` 二元三目运算，未走 i18n 词典，导致 `zh-Hant`/`ja`/`ko` 全退化为英文 | 缺失多步骤分页条件显隐可视化连线、题目标签富媒体封面及收集结果一键转多维表闭环 |

---

## 二、实时浏览器捕获的套件交互与控制台错误逐项解剖

### 2.1 思维笔记（MindNotes）：打开即狂刷 **41 条 React Flow 警告** + 未汉化控件

- **实测抓包证据（`15_mindnote`，节点 `01a2b3d3-5077-7422-aa7c-c0814e29042d`）**：
  1. 页面挂载瞬间，浏览器 `console.warn` 连续喷发 **40 条**：
     `[React Flow]: Edge type "bezier" not found. Using fallback type "default".`
     - **源码根因**（`features/forms-board-mind/mind/MindMapCanvas.tsx`）：`@xyflow/react` v12 内置的贝塞尔边类型名称是 **`"default"`**（而 `"smoothstep"`、`"step"`、`"straight"` 为其余内置类型），根本不存在名为 `"bezier"` 的注册键！生成边对象时硬编码 `type: 'bezier'` 导致每一条脑图连线在每次重渲染时都触发一次回退告警。
  2. 紧接着触发第 **41 条** 警告：React Flow attribution 隐藏配置异常警告，同时画布右下角同时裸露英文 `Mini Map` 标题与外链归属角标，且因外层高度溢出 `+57px` 被挤压在视口底边。

### 2.2 多维表格（Bitable）：TipTap 重复 `link` 扩展警告、抽屉违禁顶栏与英文硬编码种子

- **实测抓包证据（`11_bitable` & `24_bitable_interaction`，节点 `01a2b3d3-5039-7520-a430-8adf05973809`）**：
  1. **控制台警告**：`[tiptap warn]: Duplicate extension names found: ['link']. This can lead to issues.`
     - **源码根因**（`features/tables-sheets/BitableRecordSidePeek.tsx:6-11`）：`@tiptap/starter-kit` v3 已默认内置 `Link` 扩展，而 `BitableRecordSidePeek.tsx` 在未配置 `StarterKit.configure({ link: false })` 的情况下又额外注册了一次 `TipTapLink.configure(...)`，导致 ProseMirror Schema 扩展名冲突。
  2. **违背“记录即 Notion 纯块级页面”契约**：点击行首展开按钮打开右侧 `BitableRecordSidePeek` 抽屉后，记录正文上方赫然塞着一排 **10 个机械边框按钮的顶部固定格式工具栏**（粗体、斜体、标题、列表等），而非与云文档同源的无顶栏 Slash `/` + 选区亚克力浮岛。
  3. **全英文界面与种子污染**：在简体中文语言环境下，多维表标签页、视图名与字段列头大量裸露硬编码英文：`Tasks`、`Grid View`、`Kanban Board`、`Dashboard`、`Title`、`Status`、`Priority`、`Assignee`、`Due Date`，且网格右侧无横向滚动包裹导致 `"新增字段"` 按钮飞至 `x = 3401px`。

### 2.3 云文档（Cloud Docs）：双模精神分裂、受控空间双轨治理失灵与演示模式缺位

1. **Markdown 源码框与富文本块编辑器精神分裂**：
   - `2026-12-25` 总契约卷 03 明确规定：**“云文档必须只有唯一一套纯块级协同文档内核（Yjs CRDT 为线上实时真源，Markdown 仅为导入导出与本地同步序列化编解码投影），严禁出现顶部 `编辑 | 分屏 | 预览 | Markdown` 模式切换栏”**。
   - 但 `CloudDocEditorView.tsx:663-886` 不仅在顶部画出了 `阅读 | 编辑 | 建议` + `可视化 | 分屏 | Markdown` 双组切换胶囊，还让 `.md` 文档默认停留在非协同 REST 模式，要求用户手动点击 `"开启实时协同"` 才临时挂载 Yjs——这导致普通用户打开同一篇文档各自改各自的 REST 草稿，保存时互相覆盖。
2. **双轨空间治理（`live_collaborative` vs `controlled_checkout_publish`）在前端未闭环**：
   - 实测进入 WORM 受控合规空间 `公司管理制度与合规中心`（`01a2b3d2-b60c-70e7-a33a-e8eeddf0cda3`）：后端已完整实现检出草稿（`checkout`）、提交审批（`publish-requests`）、审批放行与 WORM 版本封存 API，但前端编辑器既没有自动将已发布正文锁定为纯净阅读态并引导进入隔离 `draft:{nodeId}` 协同草稿房，也缺少直观的版本 Diff 审批对比视图。
3. **页边评论轨与选区浮岛缺失**：
   - 选区工具条未使用 `@kanri/design-system` 的无框光学亚克力浮岛（`SelectionAcrylicIsland` 在全站引用为 `0`），行内文本划词锚点评论未与文档右侧页边评论轨（`MarginCommentRail` 引用为 `0`）形成联动定位。

### 2.4 Univer 电子表格与 Office / PDF 受控预览器缺陷

1. **Univer 电子表格画布坍缩与底部标签裁切**：
   - 实测 `12_sheet` 中 Univer 挂载容器底边溢出至 `y = 1045px`（超出 `900px` 视口 `145px`），用户根本看不到底部的多工作表（Sheet1 / Sheet2）切换栏与汇总状态栏；同时由于外层 Flex/Grid 未在首帧稳定宽高后触发 Univer resize，DOM 中观测到 `[522, 326, 883, 27]` 与 `0×0` 异常子 Canvas。
2. **PDF / Office（DOCX / XLSX / PPTX）预览器溢出与空白帧**：
   - `19_preview_pdf` 首屏 `<canvas>` 实测尺寸 `0×0`，外框溢出至 `y = 998px`；`16_preview_docx` 溢出至 `y = 1050px`；零信任受限空间的水印层与防下载受控预览顶栏同样堆叠了冗余的 Wiki 元数据条。

### 2.5 PWA、Web Push 推送与静态资源 404 报错

1. **点击开启浏览器推送通知必败**：
   - `components/settings/NotificationsAndUploadTab.tsx:86` 执行 `navigator.serviceWorker.register('/sw-push.js')`，但 `frontend/apps/web/public/` 下**根本不存在 `sw-push.js`**（实测 `GET http://localhost:5273/sw-push.js` 返回 **`404 Not Found`** 且 `Content-Type: text/html`），浏览器 ServiceWorker 注册直接抛 `SecurityError / MIME type ('text/html') is not executable`！
2. **PWA 离线清单与站点图标全线 404**：
   - 实测 `GET /manifest.webmanifest` → **`404`**；`GET /favicon.ico` → **`404`**；原仓已实现的 Workbox Service Worker（`sw.ts`）与 `PwaInstallPrompt` 组件在工作树重写中全部丢失。

---

## 三、给 Antigravity（反重力）的根治修复清单

1. **拔除所有“假 Yjs 头像壳”，兑现六大套件真实增量协同契约**：
   - **云文档 & 多维表记录详情页**：共用同一套零顶栏纯块级 TipTap v3 + `Y.XmlFragment` 内核（配置 `StarterKit.configure({ link: false })` 消除重复 `link` 扩展警告），接入 `@kanri/design-system` 选区亚克力浮岛与页边锚点评论轨；彻底移除顶栏 `可视化 | 分屏 | Markdown` 切换条与手动 `"开启实时协同"` 按钮；在 `controlled_checkout_publish` 空间严格区分已发布只读视图与 `draft:{nodeId}` 检出协同草稿视图。
   - **Univer 电子表格**：删除无人发送的 `msg.type === 'sheet.command'` 幽灵监听与 `1800ms` 全量 `PUT .../content` 覆盖定时器，将 Univer `ICommandService.onCommandExecuted` 的增量 Mutation 双向桥接到 `KanriYjsProvider` 的 `Y.Doc`（`Y.Map` / Op log）并由后端协同房间统一落盘快照。
   - **Excalidraw 白板 & MindNotes 思维笔记**：白板按 `element.id` 接入 `Y.Map("boardElements")` + Yjs Awareness 协作者激光笔/视口跟随；思维笔记将大纲树与脑图画布统一绑定至 `Y.Map("mindNodes")`，将 `MindMapCanvas.tsx` 中的非法 `type: 'bezier'` 修正为内置 `'default'`（或显式注册自定义柔和曲线边），彻底清零 41 条 React Flow 控制台警告。
2. **修复一屏化画布视口契约与国际化种子**：
   - 所有表格/白板/脑图/预览套件必须在 `flex-1 min-h-0 h-full overflow-hidden` 确定性高度容器内挂载，并通过 `ResizeObserver` 驱动 Univer / PDF `<canvas>` 首帧精确测量，确保底部 Sheet 标签栏与缩放控件 100% 落在 `900px` 视口之内。
   - 将 Bitable 默认视图/字段名与 Forms 模板库全面迁入五语种词典（`zh-Hans` / `zh-Hant` / `en` / `ja` / `ko`），消灭中文界面下的英文硬编码。
3. **补齐 `/sw-push.js`、PWA Service Worker 与 `/manifest.webmanifest`**：
   - 在 `public/` 与构建流水线中补齐标准 `sw-push.js`、离线缓存 Service Worker、`manifest.webmanifest` 与品牌图标，确保浏览器 Web Push 订阅与离线阅读闭环可用。
