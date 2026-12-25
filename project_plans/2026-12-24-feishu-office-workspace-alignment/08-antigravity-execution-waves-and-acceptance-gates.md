# 卷 08：全链路受影响闭包、分阶段重塑路线与活体实跑走查门禁

[← 上一卷：连接代理（MCP & AI）、收件箱与组织连接](07-unified-inbox-org-cards-im-bots-and-ai-qa.md) · [返回总纲](README.md)

把一套传统文件仓库重塑为对齐 **飞书 × Notion** 的现代化协作操作系统，最考验功力的不是画新页面，而是**动刀重塑底层在线引擎与对象模型时，把整条受影响链全部摸透咬死，并用活体运行环境的端到端实跑走查消灭一切“静态单测全绿、真点两下就卡死”的假闭环**。本卷给出全链路影响矩阵、六阶段落地路线与严苛的活体走查清单。

## 一、全链路受影响闭包核查表（动刀前必摸清的七条跨层暗线）

重塑多人在线编辑、引入关系型数据库与外部连接代理时，必须逐条核验以下上下游既有设计零破损：

| 受影响既有子系统 | 潜在连锁冲击风险 | 必须咬死的闭环衔接设计 |
| --- | --- | --- |
| **1. 三平面权限（`Teams SCP × RBAC × 12 项 ACL`）** | 跨数据库双向关联、`Rollup` 汇总、统一日历聚合、AI 对话召回或 MCP 代理接口绕过单节点 ACL 发生越权泄密；或在线 WebSocket 协同中途权限被撤仍能继续写 | 所有关联查询、日历投影、AI 检索与 MCP 工具调用统一在存储出口经过 `acl.evaluator@1.EvaluateBatch` 过滤；无权关联项返回脱敏占位；`collab/engine` 订阅 `SpaceACLEpoch` 毫秒级在线降级或踢出已失效连接 |
| **2. CAS 对象存储与两阶段孤儿 GC（`storage/blobs`）** | 云文档新画板资产、`.docx` 转换提取的图片、数据库「附件列」上传的文件未写入引用账本，被 `async-worker` 孤儿 GC 当成无主垃圾物理删光 | `collab/engine` 物化版本与 `library/bitable` 附件列变更时，统一通过窄端口向 `blobs` 维护强引用集（Reference Set），并在 GC 集成测试中加入负向保护断言 |
| **3. 空间修订号与桌面双向同步（`kanri-desktop` / `sync/desktop`）** | 云页面改走 `collab/engine` Yjs 房间后，如果不推进 `spaces` 版本与 `headRevision`，桌面同步客户端完全感知不到网页端改了文档；反之桌面端推送文件可能撞碎在线房间 | `collab/engine` 服务端权威检查点（静默 15s / 退房 / 命名里程碑）自动生成正式 `spaces` `NodeVersion`（`.md` / `.json` 快照）并推进 `headRevision`；桌面端推送修改到达时经 `collab/engine` 协调门控安全合入房间 |
| **4. 异构多存储在线热切与迁移（`system/storage` `/storage`）** | 新增的 `collab_update_log`、`bitable_*`、`automations`、`collab_tasks`、`access_requests` 表漏注册 `storage.descriptors@1` 或用了方言私有 SQL，导致控制台切 PostgreSQL / MongoDB 时漏迁崩溃 | 所有新扩展叶 100% 使用纯 `ds:"..."` 标签声明结构体与索引描述符，纳入多存储兼容矩阵与 `/storage` 在线迁移写围栏测试 |
| **5. 全文检索与语义向量索引（`domains/search` & `ai`）** | 多人在线编辑与数据库记录更新未触发索引刷新，导致 `Ctrl+K` 搜不到最新协同内容与数据库单元格文本 | `collab/engine` 版本物化与 `bitable` 行记录提交统一向 `domainevents.dispatcher@1` 投递增量索引事件，支撑标题、正文块、数据库记录与批注全维可搜 |
| **6. 高敏 Step-Up 二次提权与代理网关头透传** | Web / Console 反向代理（Nginx / Vite Proxy）漏透传 WebSocket 升级头、流式 SSE 缓冲未关或 Step-Up Bearer 令牌续接失步导致弹窗卡死 | 核对 `dev-scaffold/`、`deploy/` Nginx 模板与前端请求拦截器：确保 `/api/v1/collab/ws`、`/api/v1/realtime/*`、`/api/v1/mcp` 流式零缓冲透传，Step-Up 解锁状态以单一权威 Store 驱动弹窗消隐与原请求自动重放 |
| **7. 员工五步离职交接（Offboarding）与合规保留（Legal Hold / WORM）** | 新增的「私人区（Personal Space）」、数据库记录负责人、自动化规则创建人与个人待办在员工离职时变成悬空死数据；WORM 空间仍允许 Yjs 房间写入 | 私人空间与待办/自动化所有权接入现有离职资产一键移交流水线；`collab/engine` 与 `bitable` 写入口统一前置核验空间 `Legal Hold / WORM` 只读保护锁 |

## 二、工程落地方法论：找标杆开源仓库、引入成熟内核或直接移植源码，果断替换弱自研

面对富块云文档编辑器、CRDT 实时协同、关系型多维数据库、在线电子表格、多人无限白板、思维导图与 Office 双向互转这类历经业界数年极端边界打磨的子系统，如果让 Agent 从零“边想边手写自研”，极易造出中文输入法（IME）吞字、撤销栈串线、虚拟滚动抖动、富文本粘贴崩坏的半成品；即便仓库里此前已经存在部分简陋的自研实现（如寄居在 `locks` 里的 `yjs.go` / `collab.go`、裸封装 `yjsProvider.ts`、简易二维表 `TabularVisualEditor.tsx` 等），只要现有自研能力不够强，就应果断淘汰替换，把精力聚焦在**检索高水准宽松协议（MIT / Apache-2.0 / BSD / ISC）开源仓库、直接引入成熟内核或拉取/复制标杆源码进来裁剪移植，再把权限安全、多存储、桌面同步与交互细节彻底修透打磨到位**上：

- **什么坚守自研、什么果断借力开源的标尺**：
  - **Kanri 真正足够强、应当坚守并深化的核心护城河**：微内核静态装配与边界门禁、三平面权限引擎（`Teams SCP × RBAC × 12 项 ACL` + `SpaceACLEpoch`）、`preview / download` 双票据防泄密水印护盾、`contracts/infra/datastore` 多数据库统一抽象与在线热切、`storage/blobs` CAS 引用计数与 `kanri-desktop` 双向增量同步；
  - **优先找标杆仓库、引成熟包或直接复制/移植源码再做修复适配的复杂能力域**：
    1. **多模态 Yjs 协同与本地优先传输**：前端直接采用成熟的 `@tiptap/extension-collaboration`、`@tiptap/extension-collaboration-cursor`（底层 `y-prosemirror`）、`y-indexeddb`、`y-protocols`，并对照 **Hocuspocus、`y-websocket`、AFFiNE / BlockSuite** 等成熟开源仓库的重连状态机、Awareness 生命周期与多标签页复用源码进行移植与适配；后端基于仓库已引入的 `reearth/ygo` 与 `coder/websocket`，对照 Hocuspocus 服务端钩子机制构建权威房间、增量落盘与 CAS 版本物化，果断清退旧 `locks` 下手搓的 `Y.Text` 过渡代码；
    2. **Notion × 飞书级富块画布与页边批注/修订**：优先检索并引入或直接移植 **TipTap 官方开源块扩展集、Novel、Outline、BlockNote、AppFlowy Web** 等标杆仓库中经过实战检验的 `/` 斜杠菜单、`⋮⋮` 块拖拽手柄、多列分栏（Columns）、折叠标题、高亮块与 `Y.RelativePosition` 批注锚定源码，在其上嫁接 Kanri 的 CAS 图片上传、双票据鉴权与 `@` 组织成员/页面检索，不去从零手搓 ProseMirror 底层事务；
    3. **关系型多维数据库（Bitable）与八大视图**：直接参考并拉取/移植 **Teable、NocoDB、Focalboard** 等开源多维表格与工作区数据库的字段建模和视图交互源码，结合 **Glide Data Grid / `@tanstack/react-table` + `@tanstack/react-virtual` + `@dnd-kit`**（高密虚拟化网格、冻结列、框选填充、看板与时间轴拖拽）以及成熟表达式求值引擎（如前端公式解析配合 Go 侧 `expr-lang/expr`），替换掉原有的简易 `TabularVisualEditor.tsx`；
    4. **纯前端在线电子表格（Sheet）与 Excel 双向协同**：直接按需懒加载集成 **Univer Sheets（Apache-2.0）** 或 **FortuneSheet（MIT）** 成熟电子表格内核，配合后端已有的 `excelize/v2` 处理 `.xlsx / .csv` 导入导出与列类型推断，不去手写单元格画布与公式引擎；
    5. **多人实时无限白板与思维笔记**：白板直接集成或移植 **`@excalidraw/excalidraw`（MIT）** 并桥接至 `Y.Doc` `canvas` 容器与 CAS 资源账本；思维笔记直接集成 **`markmap`（MIT）** 或 **`@xyflow/react` / `mind-elixir`** 实现层级大纲与导图双视图无损互转；
    6. **Word 高保真双向互转与标准 MCP 服务端**：Word 导入导出结合 **`mammoth`、`docx`（MIT）、`prosemirror-docx`** 及现有 OOXML 解析链路移植打磨；MCP 服务端直接采用成熟的 Go MCP 开源实现（如 **`mark3labs/mcp-go`（MIT）** 或官方 Go SDK），把精力放在外层包裹实时 ACL 与空间作用域令牌上。
- **源码移植与二开融合准则**：凡是直接复制或裁剪迁入项目的开源源码，先核验开源协议兼容性（优选 MIT / Apache-2.0 / BSD / ISC，避开传染性 AGPL/GPL 污染主仓），保留合规许可证声明，并在迁入后立即剥离水土不服的外部耦合、对齐仓库类型门禁与主题/国际化体系、修净边界 Bug，做到“拿来即融入、融入即严密”。

## 三、六阶段重塑与演进路线（Phase 1 – Phase 6）

在不混入无关样式折腾的前提下，按底座因果依赖在现行代码树上分六个扎实阶段推进：

### Phase 1：重塑多人在线编辑与全站实时在场底座（心脏换代）
- **核心落地**：
  1. 新建 `backend/extensions/domains/collab/engine`，将 Yjs 协同彻底从 `library/locks` 剥离（`locks` 仅保留二进制文件排他/提醒锁并清理旧 `yjs.go` / `collab.go` 死代码）；
  2. 实现多模态 `Y.Doc`（`blocks` 富块树 + `pageMeta` + `annotations` + `canvas/sheets` 槽）、服务端权威 CRDT 校验（废除信任客户端明文 `snapshot` 帧）、`SpaceACLEpoch` 实时订阅毫秒级权限降级/断连，以及静默/退房自动物化 `spaces` CAS 版本与 `headRevision` 桥接；
  3. 前端 `web/` 打通默认 **TipTap v3 可视化态原生 Yjs 多人实时光标协同**、`y-indexeddb` 本地优先离线续写（遵循 DLP 离线缓存护栏）、多标签页 `BroadcastChannel` 单连接复用，以及全站真实在线状态（修复 `isOnline`）、页面顶栏实时观众头像栈与**点击头像「跟随主讲人视角（Spotlight）」**。

### Phase 2：现代工作区空间骨架、权限秒批闭环与公开站点发布
- **核心落地**：
  1. 新建 `domains/access/accessrequests`，落地无权落地页/只读顶栏/悬停引用芯片**一键申请权限 → 行动收件箱原位单键秒批（支持临时有效期）→ 申请人页面零刷新自动热解锁**完整状态机（闭合防枚举与 Step-Up 无损续接）；合流右上角统一「共享与协作者」面板并支持受控**外部访客（Guests）**；
  2. `spaces` 支持零摩擦惰性开通**「私人区（Personal Space）」**、跨空间**快捷方式（`kind: "shortcut"`）**、**无限嵌套子页面树（Page-under-Page）+ 拖拽章节自由排序 + 空间门户主页**，以及部门无主 `owner_team_no_owner` 原位一键修复；
  3. 重构左侧融合导航（`主页 / 新对话 / 行动收件箱 / 工作区日历 / 我的待办 | 私人区 | 团队协作区 | 连接代理`），并落地子树级**「公开网页站点发布（Publish to Web）」**。

### Phase 3：关系型多维数据库（`Page-as-Record`）、八大视图与 `⚡` 自动化引擎
- **核心落地**：
  1. 新建 `domains/library/bitable` 与 `domains/library/automations`：实现**行即页面（Side-Peek 半屏滑出属性 + 完整实时协同正文）**、18+ 核心字段类型、**跨库双向关联（`项目 ↔ 任务 ↔ 会议 ↔ 文档`）+ Rollup 汇总 + Formula 2.0 + 父子任务与前后置依赖**；
  2. 前端按需分包交付 **8 大视图**（虚拟化表格、分组看板、**时间轴/甘特图**、**日历视图**、画廊、列表、统计图表仪表盘、行级安全隔离收集表单）+ **数据库页面模板（`新建 | v`）** + 跨库聚合的**全局工作区统一日历（`/calendar`）**；
  3. 落地带 `maxDepth=3` 防环熔断与运行日志的 **`⚡` 数据库自动化引擎**；支持存量 `.xlsx / .xls / .csv` 三秒智能推断导入升维为关系型数据库，并按需懒加载集成 **1C1G 纯前端在线电子表格（`.xlsx` 在线协同编辑与双向导出）**。

### Phase 4：云文档 2.0 富块画布、多人实时无限白板、思维笔记与 Word 无损桥接
- **核心落地**：
  1. 升级块级 `⋮⋮` 拖拽手柄、横向拖拽直生**多列分栏（Columns）**、可折叠标题/折叠块、同步块、内嵌实时数据库视图块、网页 URL 安全解包书签卡、智能 `@人/@页面/@日期` 芯片、局部模板按钮与**一键全屏演示模式**；
  2. 落地接入 `Y.Doc` 多人同屏光标协同的**无限白板画板（Board，既可独立建文件也可内嵌文档）**与**思维笔记（大纲 ↔ 思维导图一键切换）**；
  3. 落地纯前端高保真 **`.docx` 一键转在线协同云页面**（内嵌图片自动 CAS 去重入库并登记引用计数）与云页面导出标准 `.docx`。

### Phase 5：语境划词页边批注、表情共鸣、修订建议模式与跨库待办中心
- **核心落地**：
  1. 基于 `Y.RelativePosition` + `TextQuoteSelector` 实现永不漂移的**正文黄线划词锚定与宽屏右侧页边对齐批注轨**、全面支持中文昵称的结构化 `@提及`、页面底部与评论轻量表情表态；
  2. 落地非破坏性审校**「修订建议模式（Suggesting / Track Changes）」**，支持单条或批量接受/拒绝修改建议；
  3. 新建 `domains/collab/tasks` 与左侧 `/tasks` 待办中心，打通文档待办块、批注一键转待办与数据库任务指派的双向实时勾选与到期提醒。

### Phase 6：工作区原生 AI 智能体、连接代理（MCP Server）、组织名片与外部 IM 卡片
- **核心落地**：
  1. 上线左侧 **`💬 新对话（/ai）`** 工作区对话智能体（严守实时 ACL 的跨页面/数据库/上传 Office 文档问答、带段落级引用溯源、支持预览确认式直接起草新页面与建库记录）、长文档顶栏「✨ AI 速览」与数据库 **AI 自动填充属性列**；
  2. 新建 `domains/ai/mcp` 标准 **MCP Server（`/api/v1/mcp`）** 与左下角**「连接代理」**管理面板（支持细粒度空间作用域令牌与审计流水）；
  3. 全站挂载 `<EmployeeProfilePopover>` 员工组织名片浮层、内置飞书/企微/钉钉/Webhook 结构化交互通知卡片连接器，以及预置 `项目+任务+会议+文档` 团队套包与业务稽核台账的**跨媒介模板中心画廊（`/templates`）**。

## 四、拒绝“人肉找茬员”：每一阶段的活体实跑走查与自动化门禁

除常规静态门禁（Linux/WSL 下 `make vet`、`make arch-static`、`make surface-check`、`make doccheck`、`make test` 与前端 `pnpm run api:check`、`lint`、`test`、`build`）外，**每个阶段收官前必须在运行中的真实服务环境（`dev-scaffold` 或联调实例）亲自以「超级管理员 + 普通员工 + 无权限/外部访客」三视角跑通以下活体走查**：

1. **双窗口实时并发实测**：同时打开两个独立浏览器会话进入同一篇默认可视化云文档、同一块白板与同一张数据库看板，实测逐字输入、中文输入法组词、拖拽分栏、跟随视角、断网编辑后重连合流，确认零丢字、零双脑分裂、零控制台报错或 React/WebSocket warning，且静默 15 秒后历史版本与全文检索自动追平；
2. **中途撤权与提权续接攻防实测**：在普通用户保持协同 WebSocket 打开并连续输入时，由管理员后台即时将其权限降为只读或移除访问权，实测该连接在 1 秒内被强制锁死写操作或断开；实测高敏 Step-Up 令牌过期后填表提交，确认解锁后弹窗干脆消失且原操作无损自动完成；
3. **跨库关系图谱、自动化与桌面同步联动实测**：用真实线上形态的 `.xlsx/.csv`（进粉统计、封号登记、规章 `.docx`）实跑导入升维，配置 `项目 ↔ 任务 ↔ 会议` 双向关联与 `⚡` 状态流转自动化，检查日历聚合拖拽、CAS 附件在 GC 后完好无损，以及后台配置项在前端界面的每一颗开关都真实可用、无一处假桩或断头路。
