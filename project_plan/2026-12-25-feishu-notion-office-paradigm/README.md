# Kanri 飞书 × Notion 云原生在线办公空间与 `dokidoki` 前端全栈重构实施总契约

[← 返回专题索引](../README.md) · [仓库首页](../../README.md) · [全仓工程文档总索引](../../backend/docs/README.md)

Kanri 在四象限 Go 自治微内核、异构多存储拓扑、SHA-256 内容寻址去重、三平面权限引擎（`Teams × RBAC × 12 项细粒度 ACL`）、1C1G 纯浏览器高保真 Office 预览与 Windows 零 CGO 文件同步底座之上，将终端用户前端（Web 与 Windows 桌面端）彻底重构进入 **`project-dokidoki` 统一前端架构**，全面建成兼具**飞书 × Notion 硬核在线办公骨架**与**原汁原味 `dokidoki` 鲜活光学亚克力灵气**的现代化创作空间。

## 十一项锁定顶层架构与产品规格裁定

| 序号 | 关键分水岭 | 已锁定的权威实施边界 |
|---|---|---|
| **1** | **`dokidoki` 根级 `frontend/` Monorepo 与 Node SSR 宿主拓扑** | **1:1 对齐 `project-dokidoki` 物理与包拓扑**：新建根级 `frontend/` pnpm Monorepo（`frontend/apps/{web,desktop-win}` + `frontend/packages/{host-ports,contracts-sdk,i18n,design-system,app-shell,domains/*}` + `depcruise / oxlint / eslint`），**彻底物理退役旧 `web/`（含 `web/src/features/*` 平铺遗留与 `CompoundPrimitives.tsx` 兼容垫片）及旧 `desktop-win/frontend/` 散装源码**。`apps/web` 采用 **TanStack Start + Nitro Node 22 SSR**（公开分享页 `/share/:token` 与公开表单 `/form/:token` 原生 Node SSR + 防泄密 OpenGraph 元数据，重交互工作区走零等待 CSR），同步将 `deploy/web` 与 `deploygen` 由纯静态 Nginx 升级为 Node 22 运行时容器。 |
| **2** | **`win-desktop` 双窗二合一原生客户端** | **「飞书/Notion 级桌面主工作台大窗口 + 460×680 光学亚克力同步托盘浮窗」二合一**：`frontend/apps/desktop-win` 构建全本地静态 SPA（按路由动态分包懒加载）经 `//go:embed` 嵌入纯 Go `CGO_ENABLED=0` 的 Wails v3 `kanri-desktop.exe`；提供无边框亚克力原生标题栏主工作台窗口与系统托盘同步小浮窗，双击本地同步盘 `.kanri.url` 或触发 `kanri://` 深链直接在桌面主窗口新页签 `0ms` 秒开，关主窗自动退驻托盘由 `kanri-syncd.exe` 持续守护 CFAPI 按需水合同步。 |
| **3** | **桌面端全量 Local-First 离线优先建档** | **对标 Obsidian / Anytype 的离线建树与对账恢复机制**：Web 与桌面端对已访问套件提供加密 Yjs WAL 断网续写与自动 CRDT 合并；**`desktop-win` 主窗口进一步支持无网飞行模式下在知识空间页面树中纯离线新建云文档、思维笔记、无限白板并互相打双向链接**（客户端预分配持久 UUIDv7，恢复网络后经 `POST /api/v1/spaces/{spaceId}/offline-mutations/reconcile` 按因果拓扑序自动重放建树，遇离线期父目录被删或撤权自动抢救至个人「离线冲突恢复箱」确保 100% 零丢稿；高密禁下载空间自动熔断离线落盘）。 |
| **4** | **飞书双轨多页签骨架 × 原汁原味 `dokidoki` 鲜活视觉** | **硬核办公骨架与鲜活器物灵魂合一**：空间外壳采用「左侧窄胶囊应用轨 + 可折叠/左缘悬停亚克力浮出的无限页面树 + 无边框窗口标题栏融合弹性多页签栏 `WorkspaceTabStrip` + 左右无级拖拽并排分屏 `SplitView` + 右侧镜面亚克力快览 `AcrylicSidePeek` + `Active Engine Cap = 3` 后台页签句柄热休眠」；视觉完整保留 `dokidoki` 原生鲜活个性——90%+ 净白 `#ffffff` / 净曜黑 `#141416` 零色雾画布、**默认清透樱花粉 `#f06e8e`**（配海天蓝 `#4581e1` 等 7 色切换）、渐变呼吸光标、`CoverAtmosphereScope` 封面局部柔光、无框双层 `AlertModal` 视线阶梯编舞、触底收影与 `O(1)` 水波纹、`EmojiKaomojiPicker`（Emoji + 颜文字）、微斜切标题张力与角落弹性 `ShadingIcon`。 |
| **5** | **无后缀知识空间与独立物理云盘双场域解耦** | **知识空间（`Spaces`）与物理云盘（`Drive`）职责纯净分离并双向打通**：`Spaces` 100% 采用 Notion × 飞书知识库无限嵌套无后缀页面树（隐藏技术后缀与字节体积，本地同步盘投射 `.kanri.url` 安全指针）；原始 `.pdf/.docx/.xlsx/.pptx`（单核 `@silurus/ooxml` 预览）、音视频、归档、代码配置可视化双模及**需本地编辑器 `1:1` 字节直改同步的纯 `.md` 文件**统一归入独立 `Drive`，支持一键云化升级为空间协同套件。 |
| **6** | **云文档 Block AST 真源、纯 Notion 零顶栏与双轨治理** | **结构化 Block AST（持久 `blockId`）+ Yjs CRDT 唯一真源，彻底不设顶部格式工具栏**：物理清退全部顶部工具栏，100% 依靠**镜面亚克力划词浮岛、全深度跨栏磁吸块手柄、块级微浮条与真组件 `/` 斜杠面板**完成创作与审阅，右上角保留受保护语义标签 Markdown 互转抽屉；**空间编辑支持双轨治理**——常规协作空间打开即 `0ms` 直编三态（`编辑 · 修订建议 · 阅读`、静默保存与空闲窗口版本聚合、页面防误改锁），同时支持将制度/规范空间设为**「默认纯净阅读 → 显式签出编辑/发起修订草稿 → 显式发布/提交审批」**受控模式。 |
| **7** | **独立高颜值问卷与业务收集表单（概念减法净版）** | **保留独立自治叶 `domains/library/forms`，主动剔除考试判分与主观题阅卷臃肿模块**：聚焦高颜值问卷调研（`survey`）与业务收集（`intake`），打造三栏亚克力工作台（桌面/手机仿真设计器 · 投放海报与匿名限填策略 · `RollingNumber` 完成率与 NPS/图表统计大盘），与多维表表单视图 100% 共源复用 18 类 `dokidoki` 亚克力控件，支持多页复合条件跳题、受控访客 CAS 附件安全闸口及一键/实时入多维表流转。 |
| **8** | **Notion × 飞书三层表格与「记录即富文档页面」** | **三层表格一键互转 + 打通 Notion 数据库灵魂特性**：① **多维表格 Base**（21 类字段 8 类视图服务端查询引擎、亚克力视图控制栏、21 类精致浮层单元格、万行双向虚拟滚动、Excel 级键盘选区填充柄批量粘贴，**且点开任意记录进入 `Side Peek` / 独立页签时，上半部呈现结构化属性、下半部原生自带多人 Yjs 实时协同的完整云文档正文画布与评论流**）；② **电子表格 Sheet**（Univer 五语种与暗色主题桥、命令级增量 Yjs 协同零失焦、静默保存、多工作表 `.xlsx/.csv` 双向互转）；③ **文档内联增强表**（列宽拖拽、合并拆分、底色、一键升级多维表）。 |
| **9** | **六大套件深水区 + 一键「▶ 沉浸演示与视角跟随」** | **死磕六大可编辑套件并原生闭环会议投屏汇报**：完整打磨【**云文档 · 专业表单 · 多维表格 · 电子表格 · 无限白板 · 双向思维笔记**】六大套件（白板图片落盘 CAS + 元素级增量 Yjs；思维笔记子弹大纲 ↔ 可视化导图 ↔ 同屏双联实时互编）；同时为云文档、思维笔记与白板内置**飞书式一键「▶ 演示模式（Presentation Mode）」**（按标题/分节自动光学切页全屏放映、主讲人激光笔、多人会议 `Follow Me` 实时视角跟随、放映态内嵌投票/图表/多维表实时可点），配合云盘 `.pptx/.pdf` 放映台彻底闭环团队汇报。 |
| **10** | **AI-Native 一级主导航常驻 + 原位创作双入口** | **高调清晰的 AI-Native 双入口体验**：左侧窄胶囊应用轨**常驻独立一级「AI 助手 & Agent」主入口**（聚合跨空间权限感知 RAG 多轮对话、`#blockId` 精准快览溯源与可视化 MCP 外部工具编排；后台未配置模型时呈现精致五语种引导空状态，清零裸英文），同时在云文档空行空格/`/ai`、划词亚克力浮岛、表单一句话生成题目与多维表记录总结中原位流式唤醒。 |
| **11** | **`console/` 独立治理边界与七大跨端关系链死锁门禁** | **`console/` 保持干净利落的高密度运维工作台风格**（不混入二次元灵动风），全量清退 `admin-api.ts` 手写影子类型、新增跨空间表单与套件治理视图及五语种对齐；`cli/` 同步云原生导入导出；以 8 项前后端静态 AST/依赖图红灯门禁与 Chromium/WebKit 双引擎活体走查锁死七大跨端关系链，零半成品留给用户人工找茬。 |

## 系统全景拓扑

```mermaid
flowchart TB
    subgraph FrontendMonorepo["根级 frontend/ 统一 dokidoki pnpm Monorepo"]
        WebApp["apps/web（TanStack Start + Nitro Node 22 SSR）\n/share/:token & /form/:token 原生 SSR + OpenGraph\n登录工作区零等待 CSR · deploy/web Node 22 容器"]
        WinApp["apps/desktop-win（Wails v3 双窗二合一本地静态 SPA）\n1. 无边框亚克力桌面主工作台大窗口（Local-First 离线 UUIDv7 建档）\n2. 460x680 光学亚克力系统托盘同步浮窗（.kanri.url 0ms 页签秒开）"]
        SharedPkgs["共享单向包底座 packages/*\nhost-ports(web + desktop-win) <- contracts-sdk <- i18n\n<- design-system(#f06e8e 鲜活亚克力) <- app-shell(双轨多页签分屏) <- domains/*"]
        WebApp --> SharedPkgs
        WinApp --> SharedPkgs
    end

    subgraph NativeAndGov["原生同步守护、管理控制台与 CLI"]
        SyncDaemon["desktop-win/ Go 零 CGO 宿主与 kanri-syncd.exe\nCFAPI 按需水合 · 本地 SQLite 离线建树账本 · Win32 凭据隔离"]
        Console["console/ 高密度管理控制台\nOpenAPI 零影子派生 · 公开/内部表单与套件治理 · 五语种对齐"]
        CLI["cli/ kanri-cli\nOpenAPI 契约同步 · 云原生套件导入导出与巡检"]
        WinApp --> SyncDaemon
    end

    subgraph Microkernel["backend/ 纯 Go 四象限自治微内核（零跨叶直接导入）"]
        Contracts["聚合契约真源\nfinal-openapi.yaml + surface-lock.json + site/config"]
        Spaces["domains/library/spaces\n无限页面树 · 离线 UUIDv7 对账与恢复箱 · spaces.node-lifecycle-hooks@1"]
        Collab["domains/collab/{engine,comments,interactions,tasks}\nYjs 增量房间 · Block AST 物化 · 演示 Follow Me · 红绿修订 · #blockId 任务"]
        Forms["domains/library/forms（概念减法纯收集净版）\n问卷调研/业务收集 · 复合跳题 · 访客 CAS 附件闸口 · 图表统计"]
        Bitable["domains/library/bitable\n21 字段 8 视图服务端查询 · 记录自带富文档协同房间 · 双向关联汇总"]
        Security["domains/access/* + library/{locks,approvals} + ai/*\n三平面鉴权 · 受控空间签出审批草稿 · 动态水印 · AI RAG & MCP"]
    end

    SharedPkgs --> Contracts
    SyncDaemon --> Contracts
    Console --> Contracts
    CLI --> Contracts
    Contracts --> Spaces & Collab & Forms & Bitable & Security
```

## 分卷实施契约导航

| 卷号与文档 | 职责边界 | 核心契约交付物 |
|---|---|---|
| **卷 01**：[现行源码 X 光穿透审计与旧遗产物理清退台账](01-codebase-xray-and-retirement-ledger.md) | 源码取证与除旧 | 揭穿 `v0.1.0-rc.35` 兼容垫片与零挂载死代码假象、盘点全量病灶与考试冗余模块、绑定波次的物理删除台账（含退役根级 `web/` 与 `desktop-win/frontend/`）。 |
| **卷 02**：[根级 `frontend/` Monorepo、Node SSR、双轨壳层与双窗 Local-First 桌面端](02-dokidoki-monorepo-ssr-and-dual-window-desktop.md) | 前端与桌面端顶层底座 | `frontend/` 单向包拓扑、`apps/web` TanStack Start Nitro SSR 与 `deploy/web` 容器升级、飞书双轨多页签分屏 × 原汁原味樱花粉 `dokidoki` 外壳、Wails 双窗与离线 UUIDv7 建档状态机。 |
| **卷 03**：[云文档 Block AST 真源、纯 Notion 零顶栏亚克力交互与双轨编辑治理](03-cloud-docs-zero-toolbar-and-dual-track-governance.md) | 云文档（`.kdoc`） | 持久 `blockId` Block AST + Yjs 真源、零顶栏铁律（镜面亚克力划词浮岛 + 全深度跨栏块手柄 + 块微浮条 + 真组件 `/` 面板）、常规 `0ms` 直编 × 制度空间受控签出审批双轨状态机、正文红绿修订与受保护 Markdown 抽屉。 |
| **卷 04**：[独立高颜值问卷与业务收集引擎（概念减法净版）及三栏工作台](04-standalone-forms-studio-and-intake-engine.md) | 专业表单（`.kform`） | `domains/library/forms` 剔除考试阅卷冗余后的纯净 Schema 与 OpenAPI、访客 CAS 附件安全闸口、共源 18 类亚克力控件、三栏工作台、`/form/:token` Node SSR 首屏与多维表联动。 |
| **卷 05**：[Notion × 飞书融合三层表格体系与「每一行记录即富文档页面」](05-three-tier-tables-and-record-rich-pages.md) | Base · Sheet · 内联表 | 多维表 21 字段 8 视图服务端查询引擎/视图控制栏/万行虚拟网格/键盘选区粘贴、**记录 `Side Peek` 上属性下 Yjs 协同富文档正文**、Univer 五语种暗色与命令级增量协同/`.xlsx` 双向互转、三层一键互转桥。 |
| **卷 06**：[无限白板、双向思维笔记、一键沉浸演示、AI-Native 双入口与初期直觉细节](06-whiteboard-mindnotes-presentation-ai-and-delights.md) | Board · MindNote · 演示 · AI · 效率生态 | 白板 CAS 图片与元素级 Yjs、思维笔记大纲↔导图↔双联同屏实时互编、**一键「▶ 演示模式 + 激光笔 & Follow Me」**、左侧常驻「AI 助手 & Agent」+ 行内 AI、14 项初期必杀直觉细节。 |
| **卷 07**：[七大跨端关系链契约全量对齐与八项自动化静态门禁](07-seven-relational-contract-chains-and-guards.md) | 全栈一致性与防回潮守卫 | OpenAPI 零影子链、五语种与全树 `.tsx` AST 零裸英文守卫、9 大节点生命周期动作、Local-First 离线对账链、三平面安全×水印×双轨签出×`console` 治理链、深链与 Node SSR 交付链。 |
| **卷 08**：[分波次实施路线（Wave 0–Wave 8）与双引擎活体实跑终验](08-phased-waves-and-verification-closure.md) | 执行编排与准出门禁 | 9 个有向无环独立可验收波次、同提交除旧准则、Chromium/WebKit 双引擎 + Windows 原生双窗端到端走查剧本、`spi-arch-auditor` 与 `ui-craft-reviewer` 双审计闭环。 |
