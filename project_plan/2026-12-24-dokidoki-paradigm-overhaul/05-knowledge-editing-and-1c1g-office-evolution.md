# 卷 05：知识生产力、可视化优先编辑与 1C1G Office 体验精进

[← 上一卷：`web/` 知识工作区底座重塑](04-web-workspace-architecture-and-craft.md) · [返回总纲](README.md) · [下一卷：`console/` 治理控制台重塑 →](06-console-governance-workbench-redesign.md)

Kanri 的产品灵魂是一套**对团队全员零门槛友好、兼具 GitHub 式版本严谨度与 1C1G 轻量自托管亲和力的协作知识与文件仓库**。结合现有代码树对 `web/src/features/editor/`、`web/src/features/preview/` 及后端 `domains/library/{spaces,locks,officeedit}` 的深度剖析，本卷规划三大核心业务体验的收敛与进化方案。

## 一、可视化优先（Visual-First）双模无损编辑架构统一

### 1. 现状代码症结

当前 `web/src/features/editor/` 已探索性落地了多类可视化编辑器：
- Markdown：`WysiwygMarkdownEditor.tsx`（25.5 KB，基于 Tiptap v3）+ `MarkdownEditor.tsx`（21.3 KB，基于 CodeMirror 6）+ `MarkdownCodeEditor.tsx`（15.2 KB）；但同时维护了 `MarkdownToolbar.tsx`（**33.2 KB**）与 `WysiwygFormatToolbar.tsx`（**27.6 KB**）两套近 61 KB 的庞大平行工具栏，概念重复、快捷键与上传占位逻辑各自为政；
- 结构化表格：`TabularVisualEditor.tsx`（31.3 KB，覆盖 CSV / TSV）；
- 结构化配置与规则：`StructuredConfigVisualEditor.tsx`（26.9 KB，覆盖 JSON / YAML / TOML / INI / ENV）与 `IgnoreRulesVisualEditor.tsx`（24.0 KB，覆盖 `.gitignore` / `.kanriignore`）；
- **协同与状态撕裂隐患**：`KanriYjsProvider` 目前仅挂载于 CodeMirror 6 文本编辑器（`y-codemirror.next`），当用户默认处于可视化模式（Tiptap / 表格网格 / 配置键值面板）时，实时多人协同、独占签出锁（Checkout Lock）与本地 IndexedDB 草稿恢复之间的状态归属尚未形成统一状态机。

### 2. `UnifiedEditorShell` 复合插槽与无损双模编排设计

将所有文本与结构化文件的在线编辑收敛进统一的 **`UnifiedEditorShell`** 复合插槽架构（`Shell.Header` · `Shell.ModeSegment` · `Shell.ToolbarSlot` · `Shell.Stage` · `Shell.SessionFooter`）：

```mermaid
flowchart LR
    File["打开可编辑文本/结构化节点"] --> Router["EditorFamilyResolver\n按扩展名 / MIME / 用户偏好路由"]
    Router --> MD["Markdown 族\n默认：Tiptap 可视化舞台\n可切：分屏对照 / CodeMirror 源码"]
    Router --> TAB["表格数据族（CSV / TSV）\n默认：虚拟化电子表格网格\n可切：RFC-4180 原始源码"]
    Router --> CFG["结构化配置族（JSON / YAML / TOML / INI / ENV / Ignore）\n默认：分节 Schema/键值与注释保真表单\n可切：语法高亮源码"]
    Router --> CODE["代码与脚本族（Go / TS / Python / SQL / Shell 等）\nCodeMirror 6 源码舞台 + 结构大纲跳转"]

    MD & TAB & CFG --> Codec["LosslessRoundtripGate\nAST 注释/未知块/缩进风格保真编解码器"]
    Codec --> Commit["原子保存 / 草稿自动持久化 / 409 三路语义合并"]
```

1. **可视化默认体验 + 一键跟手双模热切**：
   - 面向非技术与综合协作场景，Markdown、CSV/TSV、JSON/YAML/TOML/INI/ENV 与忽略规则文件默认以**可视化模式**呈现在主舞台，同时在会话顶栏配备跟手拖拽 `Segmented` 模式切换器（`可视化` ↔ `源码`，Markdown 额外支持宽屏 `双栏实时对照`），记住用户按文件族的局部偏好但随时可切；
   - 模式切换通过 `MorphSwap`（`160ms` 微缩放 + 瞬态柔和微模糊）原位平滑交接，并保持当前阅读滚动比例（Scroll Anchor Sync）不跳回文档顶部。
2. **注释与未知语法零丢失往返（Lossless Round-Trip Invariant）**：
   - YAML / TOML / INI / ENV / Ignore 可视化编解码器采用基于 CST / 行级 Token 锚点的增量原地修改（例如使用 `yaml` 库的 `parseDocument` CST 节点修改而非 `JSON.stringify(parse(src))`），100% 保留原有行首/行尾注释、空行分组与原始键顺序；
   - Markdown 可视化模式通过 `RawPreservationExtensions` 原样保护 HTML 自定义块、数学公式（KaTeX）、Mermaid 图表、双链 `[[Page|Alias]]` 与 YAML Frontmatter 属性卡；当源码存在无法解析的语法错误时，切换至可视化态不在后台静默覆写损坏文本，而是在顶栏呈现柔和语法诊断条并精确定位至出错行。
3. **统一命令注册表与精简工具栏（裁掉 61 KB 双轨冗余）**：
   - 抽取编辑器无关的 `DocumentCommandBus` 与统一的 CAS 拖拽/粘贴内联占位上传控制器，让可视化态浮动气泡菜单（`SelectionBubbleMenu` / `/` 斜杠菜单）与源码态共享同一套动作语义、快捷键映射及输入法组词保护。
4. **协同编辑与签出锁清晰契约**：
   - **独占/建议签出锁模式（单人编辑）**：所有可视化与源码编辑器均完整支持，自动续租锁心跳并写入本地 IndexedDB 崩溃恢复草稿；
   - **Yjs CRDT 多人实时协同会话**：在 Markdown 与纯文本场景下，将 Yjs `Y.Text` / `Y.XmlFragment` 会话显式分型——源码协同绑定 `Y.Text`，或通过统一文档事务桥同步；对结构化表格与配置文件的多人同时点击“协同编辑”，自动引导为带实时在线占用者头像提示的**轻量签出锁保护模式**（避免两个客户端对同一份 YAML/CSV 文本做非结构化字符级 CRDT 拼接导致语法损毁），消除静默数据写坏风险。

## 二、1C1G Office 预览单核收敛与外置 OnlyOffice 韧性协同

### 1. 清退多代叠床架屋的旧 Office 预览组件

当前 `web/src/features/preview/` 同时存在新旧两代 Office 预览代码：
- 新一代高保真内核（基于 `@silurus/ooxml@0.91.2` Rust/WASM + Canvas 2D）：`WordCanvasViewer.tsx`（22.4 KB）、`ExcelCanvasViewer.tsx`（22.6 KB）、`SlideCanvasViewer.tsx`（27.4 KB）；
- 早期遗留预览层：`OfficeDocumentViewer.tsx`（34.4 KB）、`SpreadsheetPreviewViewer.tsx`（20.4 KB）、`PresentationSlideViewer.tsx`（20.4 KB）、`DocxNativeViewer.tsx`（10.5 KB）。

**概念减法收敛方案**：
- 以 **`@silurus/ooxml`（含按需懒加载的 `legacy-office` 与 `opendocument` 扩展）** 作为浏览器端只读预览的唯一主力高保真渲染内核（桌面级分页排版、Excel 多工作表/公式栏/选区求和计数聚合、PPT 缩略胶片轨与演讲备注、加密文档密码输入弹窗、零外部字体网络请求的本地 CJK 字族匹配与卸载确定性 `destroy()`）；
- 服务端仅保留一条**高密级安全策略路径**：当空间或文档密级标签开启强制服务端水印或禁止原始字节流下发（`server_always` / `ForceRaster`）时，路由至 `PdfCanvasViewer` / 安全光栅化页流；
- 经回归测试确认覆盖全部格式分支后，彻底清退旧 `SpreadsheetPreviewViewer.tsx`、`PresentationSlideViewer.tsx` 及冗余包装分支，减少约 70 KB 维护负担与分包体积。

### 2. 外置 OnlyOffice 计算节点（含 NAT 后自建节点）的无感韧性体验

针对 1C1G 主服务器运行 Kanri 核心三容器、另由独立计算节点（如家庭服务器或按需唤醒主机）承载 OnlyOffice Document Server 的典型拓扑：

- **零阻塞乐观探测与原位优雅回退**：
  - 用户在 Office 文件页点击“在线编辑”或默认进入文档舞台时，`domains/library/officeedit` 通过带 `singleflight` 短缓存与 `gobreaker` 熔断器的健康探针快速判定外置节点可达性（超时严格钳制在短窗口内，绝不让离线外置节点拖挂主站线程）；
  - 一旦外置节点离线、未开机或熔断开启（返回 `HTTP 200` + `mode: "readonly_fallback"` + `fallbackReason`），前端在同一舞台容器内**零白屏、零报错弹窗**保持 `@silurus/ooxml` 本地高保真只读预览，仅在文档顶栏呈现温和克制的状态胶囊（如“外置 Office 编辑节点当前离线，已切换为本地高保真只读预览 · [重试连接] / [下载编辑后上传新版本]”）；
  - 当外置节点恢复在线后，点击重试即可获取签出锁并在原舞台平滑切入协同编辑会话，保存回调经 `spaces.version-writer@1` 生成不可变新版本（`vN+1`），完整保留历史版本对比与一键回滚。

## 三、深化 GitHub 灵感的资料与知识仓库体验

让 Kanri 既比 Git 仓库对非程序员友好十倍，又具备 GitHub 般让人安心的结构感与可追溯质感：

1. **目录视图自动内联渲染 `README.md` 导览画布**：
   - 进入任意空间根目录或子文件夹时，在清爽的文件列表/网格下方自动流式渲染当前目录内的 `README.md`（支持目录锚点、相对路径图片 CAS 安全解析与一键原位进入可视化编辑），让每个部门文件夹天然成为自解释的知识门户。
2. **每一次空间修订（Space Revision）具备清晰的“提交叙事”**：
   - 在单文件编辑保存、多文件拖拽批次上传与桌面端批次同步中，支持可选的一句话修订摘要（未填时自动按操作语义生成简洁摘要，如“更新 3 份财务表格，新增 2 张架构图”）；
   - 空间时间线抽屉与单文件历史对比支持按修订号查看批次变更文件清单、结构化表格行列级语义 Diff（CSV/JSON/YAML 结构级对比，而非难读的纯文本行对比）与非破坏性单键回滚。
3. **键盘流高速导航（GitHub 级肌肉记忆）**：
   - 在浏览态按下 `/` 或 `t` 即刻唤起 `0ms` 瞬发当前空间文件模糊快跳器；按下 `e` 直接切入当前文档默认可视化编辑态；目录面包屑每一级节点均支持点击下拉快速横跳兄弟文件夹及拖拽文件移入。
