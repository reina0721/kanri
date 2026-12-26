# 卷 03：云文档结构化 Block AST 真源、纯 Notion 零顶栏亚克力交互与双轨编辑治理

[← 上一卷：根级 `frontend/` Monorepo 与双窗桌面端](02-dokidoki-monorepo-ssr-and-dual-window-desktop.md) · [返回总契约](README.md) · [下一卷：独立高颜值收集表单与三栏工作台 →](04-standalone-forms-studio-and-intake-engine.md)

知识空间内的云文档（底层标识 `.kdoc`，界面完全隐去后缀）彻底告别纯 `.md` 文本往返的天花板与顶部拥挤按钮带，确立**「带持久 `blockId` 的结构化 Block AST + Yjs CRDT 唯一权威真源」**、**「纯 Notion 极简零顶栏光学亚克力交互」**与**「常规协作空间 `0ms` 直编 × 制度规范空间受控签出发布」**双轨治理契约。

## 结构化 Block AST + Yjs CRDT 权威数据模型

### 1. 双平面 CRDT 房间协议（`domains/collab/engine`）

- **`Y.Map("pageMeta")`（页面头图、版式与结构化属性真源）**：
  - `title`: 页面大标题（在画布顶行输入时实时同步更新左侧无限页面树与顶部工作页签标题，零重命名弹窗）；
  - `icon`: `{ kind: "emoji" | "animated_vector", value: string }`；
  - `cover`: `{ source: "preset" | "cas_blob", value: string, focalY: number }`（挂载 `CoverAtmosphereScope` 自动提取 `OKLCH` 双钳制局部柔光烘托页头空气感，支持按住封面上下拖拽调整纵向取景比例）；
  - `stageWidth`: `"reading" (820px) | "wide" (1180px) | "full" (100%)`、`fontStyle`: `"sans" | "serif" | "mono"`、`smallText`: `boolean`、`pageLocked`: `boolean`（常规空间防误改页面锁）；
  - `properties`: 可折叠的结构化页面属性栏（负责人、状态、标签、关联页面、复审日期及自定义属性）。
- **`Y.XmlFragment("blocks")`（全节点持久 `blockId` 块树真源）**：
  - 每一块级节点（段落、H1–H4 标题、无序/有序/任务列表、多栏容器 `columns` 与列 `column`、可编辑折叠块 `toggle`、语义提示卡 `callout`、高亮代码块、数学公式、Mermaid 图表、内联增强表、图片/音视频/云盘附件卡、网页书签卡、行内实时投票 `poll`、跨文档同步块 `syncedBlock`、原位可交互套件内嵌块 `suiteEmbed`）均持有不可变短 UUID **`blockId`**；
  - 回车分裂新块自动铸造新 `blockId`，复制粘贴或整篇克隆时自动确定性重映射 `blockId` 杜绝同页碰撞；所有块统一支持 10 档清透 `OKLCH` 背景底色、对齐方式与缩进层级。

### 2. 服务端四路原子物化与受保护标签 Markdown 双向抽屉

协同房间刷盘或归档历史版本时，后端 `domains/collab/engine` 原子完成四路派生：

1. **不可变结构化 CAS 版本快照**：将规范化 Block AST JSON + `pageMeta` 写入 CAS 生成新修订版（保障任意历史版本 `1:1` 无损还原分栏、色彩、投票与内嵌视图）；
2. **全文检索与 AI RAG 索引文本抽取**：递归抽取标题、各级块文本、表格单元格与 Callout 文字投递至 `search.engine` 与 `ai.assistant`（保留 `blockId` 偏移以支撑搜索与 AI 回答精确跳至具体段落）；
3. **块级精准双向链接（`kb_node_links`）**：记录 `sourceNodeId + sourceBlockId -> targetNodeId (+ targetBlockId)`，在文末与侧边反向链接区直接展示引用上下文句子并支持一键滚达对应块；
4. **基于持久 `blockId` 的协作任务同步（`collab_tasks`）**：以稳定的 `nodeId:blockId` 幂等双向同步正文复选框任务勾选态、`@成员` 负责人与 `@日期` 截止提醒，彻底根治旧版按行号 `line:N` 一插段落就错位的缺陷。

**右上角 `⋯ 更多 → Markdown 源码检视与无损导入导出抽屉`**：
- 主舞台严禁放置割裂的「可视化 / 分屏 / 源码」切换条；技术成员需要批量拷贝或检视 Markdown 时，从右上角 `⋯` 滑出右侧亚克力源码抽屉；
- 标准块直出纯净 GFM Markdown；超出 Markdown 表达力的高阶结构块（多栏、跨文档同步块、实时投票、内嵌套件）序列化为确定性受保护语义容器标签（如 `<kanri-columns ratios="50,50" block-id="...">...</kanri-columns>`、`<kanri-embed suite="form" node-id="..." />`），编辑文字后导回画布时高阶块结构与 `blockId` 100% 无损保留；同时支持一键导出标准 `.md`、高保真 `.docx`、带书签目录 `.pdf` 与独立离线 `.html`。

## 纯 Notion 极简零顶栏光学亚克力交互体系

**核心设计戒律**：云文档舞台**完全不设任何顶部常驻或可钉住的格式工具栏**（物理删除 `MarkdownToolbar.tsx`、`WysiwygFormatToolbar.tsx` 与 `PinnableFormatBar.tsx`），将 100% 纵向空间留给封面氛围光、大标题呼吸光标与沉浸正文，所有排版与插入能力由四组随手即来、用完即隐的 `dokidoki` 镜面亚克力微交互承载：

### 1. 镜面亚克力划词浮动气泡岛（`SelectionAcrylicIsland`）

选中任意文本首帧，顺沿选区上方（触顶自动翻转下方）以 `--dkf-ease-out-max` 卷轴揭开无框镜面亚克力胶囊（`blur(20px) saturate(180%)` + 顶部镜面高光 + 银灰樱花空气柔影）：

- **块型瞬切下拉**（正文 / H1–H4 / 无序 / 有序 / 待办任务 / 引用 / 代码块 / Callout / 折叠块）；
- **字形修饰与 10×2 `OKLCH` 调色九宫格**：加粗、斜体、下划线、删除线、行内代码、行内公式 $\Sigma$、**10 色高可读文字色 + 10 色清透荧光高亮底色**（自动适配深浅画布对比度并记忆最近使用色，附一键清除格式）；
- **双链与外链复合拾取器（`Ctrl/Cmd + K`）**：既可即时模糊检索空间内任意云文档/表单/多维表/具体 `#blockId` 标题建立动态同步图标胶囊，也可粘贴外部 URL 并一键切换展示形态（行内链接 / 标题胶囊 / 展开网页书签卡）；
- **审阅与智能三联动作**：**`💬 划词评论`**（绑定 Yjs `RelativePosition` 锚点滑出页边批注卡）、**`✍️ 提修订`**（原位把选中文本转为红删绿增修订态）、**`✨ AI`**（流式对比预览润色、精简、扩写、纠错、五语种互译、提炼行动项）。

### 2. 全深度嵌套感知与跨栏磁吸块手柄（`NestedBlockHandle`：`+` 与 `⋮⋮`）

- **任意嵌套深度稳定命中**：基于指针坐标与 ProseMirror `$pos` 祖先链解析，无论光标位于顶层段落，还是深入**多栏布局某一列内部、折叠块内部、Callout 提示卡内部或嵌套列表项**，块左侧热区均精准浮现紧凑的 `+`（在当前块下方新增块并唤起 `/` 面板）与 `⋮⋮`（单击弹出块级亚克力菜单 / 按住起拖）；
- **拖拽直达多栏排版**：按住 `⋮⋮` 拖动块时，移至目标块上下缘显示水平樱花粉插入线；**移至任意现有块左右侧 `36px` 边缘热区时，亮起纵向樱花粉磁吸分栏指示线，松手即刻自动将两块并排合成为双栏（或扩展至最多 4 栏）**；从多栏拖出最后一列自动平滑坍缩回单栏；
- **`⋮⋮` 块级上下文亚克力菜单**：10 档块背景底色、`Turn into` 全块型无损互转、**复制此块深链（`#blockId`）**、对此块发起评论、**转为跨文档同步块（Synced Block）**、在右侧 `Side Peek` 预览关联、复制副本与删除。

### 3. 块级专属上下文微浮条（`BlockContextMicroBar`）

不占顶部全局空间，仅当焦点或指针进入特定复合块时在该块右上角或选区边缘轻巧浮现：
- **内联表格微浮条**：框选多格时浮现「合并 / 拆分 / 10 色底色 / 对齐 / 标题行锁定 / 按列排序 / **一键升级为多维表格**」；
- **代码块 / Mermaid / 公式微胶囊**：语言搜索切换、一键复制（`MorphSwap` 微模糊勾选回执）、自动换行、Mermaid「源码 ↔ 图表 ↔ 双栏」同位微模糊切换；
- **图片 / 附件 / 内嵌套件微胶囊**：无级拖拽圆角调宽手柄、对齐切换、图注输入、打开 `Lightbox` 高清画廊、内嵌套件「切换视图 / 在分屏打开 / 全屏打开」。

### 4. 真组件级 `/` 斜杠命令面板与高阶交互块

支持五语种名称、英文关键词与中文拼音首字母快筛（全程校验 `!isComposing` 保护中文输入法选词），**100% 渲染为真实 React `NodeView` 交互组件，零 `:::directive` 裸文本**：

| 高阶交互块 | 交互与后端联动契约 |
|---|---|
| **多栏容器（`ColumnsBlock`）** | 2 ~ 4 栏并排，列间悬停浮现亚克力拖拽分隔条（实时浮显宽度百分比，双击等分，窄容器 `@container < 640px` 自动响应式堆叠为单列）。 |
| **可编辑折叠块（`ToggleBlock`）** | 摘要行支持直接富文本编辑，旋转三角驱动 `CollapsibleRegion`（`0fr ↔ 1fr`）平滑折叠展开内部任意嵌套子块。 |
| **行内实时投票（`PollBlock`）** | 原位卡片配置单选/多选、实名/匿名与截止时间；读者直接点击选项投票，`RollingNumber` + 双波流光条实时跳动票数与头像（持久化于 `domains/collab/interactions`）。 |
| **跨文档同步块（`SyncedBlock`）** | 激活时浮现清透樱花粉细呼吸框与「已在 N 篇页面同步引用 ▾」溯源下拉；任一引用页编辑均通过后端同步块房间实时广播至全部宿主页面，支持单页一键「解除同步转为独立块」。 |
| **智能 `@` 拾取胶囊（`SmartMentionPill`）** | 输入 `@` 秒弹三合一亚克力检索面板：**`@成员`**（悬浮展示员工名片，保存时校验阅读 ACL 并推送收件箱提及通知）、**`@页面/表单/表格`**（实时同步目标最新图标与无后缀标题）、**`@日期`**（支持 `@今天` / `@明天` / 自然日期拾取与到期提醒）。 |
| **原位可交互套件内嵌块（`SuiteEmbedBlock`）** | 支持在正文内原位可交互嵌入**专业表单**（文内直接填表提交）、**多维表格指定视图**（文内直接筛选/切看板/改格）、**电子表格选定工作表**、**无限白板**与**思维笔记**（实时执行目标节点独立 ACL 与动态水印）。 |

## 双轨空间编辑治理：常规 `0ms` 直编 × 制度空间受控签出发布

在空间设置（`Space.editingGovernanceMode`）与目录策略上原生支持两种互补的治理心流，彻底解开“日常丝滑创作”与“严肃企业制度管控”的矛盾：

```mermaid
stateDiagram-v2
    state "轨 A：常规协作空间（默认 collaborative_live）" as Live {
        [*] --> LiveEditing: 具备 edit 权且未开页面防误改锁（0ms 直入可编辑画布，呼吸光标就绪）
        [*] --> LiveSuggesting: 仅具备 suggest/comment 权
        [*] --> LiveViewing: 仅具备 preview 权或开启了 Page Lock 防误改锁
        LiveEditing --> LiveSuggesting: 拖拽右上角三态分段器至『修订建议』
        LiveSuggesting --> LiveEditing: 切回『编辑』
        LiveEditing --> LiveViewing: 切至『阅读』或点亮『锁定页面防误改』
    }

    state "轨 B：受控制度/规范空间（controlled_checkout_publish）" as Controlled {
        [*] --> PublishedRead: 所有人打开默认呈现纯净权威正式版阅读态（零误触改写）
        PublishedRead --> CheckedOutDraft: 点击右上角『签出修订 / 发起草稿』（获取 library/locks 签出凭据或创建受控草稿修订分支）
        CheckedOutDraft --> PendingApproval: 开启目录审批时点『提交审批发布』（进入 library/approvals，支持新旧块级红绿对比）
        CheckedOutDraft --> PublishedRead: 未开强制审批时点『发布正式版』（原子归档新版本并释放签出态）
        PendingApproval --> PublishedRead: 审批通过自动晋升为最新正式版（普通读者全程只见已批准正式版）
    }
```

1. **常规协作空间版本静默聚合**：
   - 编辑动作实时流式同步至 Yjs 房间与本地加密 WAL，顶栏仅以微状态点静默指示同步脉搏，绝不弹窗索要保存；
   - 服务端按「连续 5 分钟空闲窗口或最后一位在线协作者离开房间」自动合并期间增量为一条带结构化变更摘要的正式修订记录；按 `Ctrl/Cmd + S` 可随时手动封存带备注的里程碑快照。
2. **受控制度空间严谨闭环**：
   - 企业可将《员工手册》《安全合规红线》《SOP 制度库》空间或目录设为 `controlled_checkout_publish`；
   - 签出修订期间，普通读者访问该页面依然秒开**上一已发布的权威正式版**，签出人（及受邀协审人）在隔离的**草稿协同房间（`draft:{nodeId}`）**内享受完整的零顶栏亚克力编辑与红绿修订体验，顶栏悬浮清晰的温润双色亚克力草稿提示条（`正在编辑未发布修订草稿 · [对比正式版差异] · [放弃草稿] · [发布 / 提交审批]`）。

## 正文级红绿修订建议（Suggesting Mode）与防碰撞页边评论轨

- **ProseMirror 事务级正文修订拦截**：切入 `修订建议` 态后，一切键入、粘贴与格式修改自动包装为带作者专属色与 `suggestionId` 的翠绿增补标记（`suggestionInsert`），一切退格与删除不抹除原字而是转为珊瑚红删除线标记（`suggestionDelete`）；文档编辑者点击标记或右侧审阅卡片即可**单条一键采纳 / 拒绝**或**全篇批量采纳**，原子写入 Yjs 状态并记入审计。
- **防碰撞页边浮动评论轨（`MarginCommentRail`）**：划词评论与块级评论在宽屏正文右侧按各自 Yjs `RelativePosition` 实时纵坐标对齐排布，内置弹簧防重叠推挤布局算法，支持图片灯箱附件、`@` 提及与 `EmojiKaomojiPicker` 颜文字快捷表态。
