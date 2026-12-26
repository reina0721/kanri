# 卷 08：分波次实施路线（Wave 0–Wave 8）与双引擎活体实跑终验

[← 上一卷：七大跨端关系链契约与八项静态门禁](07-seven-relational-contract-chains-and-guards.md) · [返回总契约](README.md)

全栈重构按 **9 个有向无环、每波次独立可编译、可测试、同提交物理清退旧遗产的实施波次（Wave 0 – Wave 8）** 推进。所有 `backend/`、`frontend/`、`console/`、`cli/` 与 `dev-scaffold/` 的构建、测试与热重载联调统一在 Linux / WSL / 容器环境内执行；`desktop-win/` 涉及 Win32 / CFAPI / Wails v3 原生双窗编译与集成测试在 Windows 环境执行。

## 九大实施波次拓扑（Wave 0 – Wave 8）

```mermaid
flowchart TB
    W0["Wave 0：后端底座对齐与表单概念减法\nforms 净除考试阅卷冗余 · bitable 记录富文档房间契约 · spaces 离线 UUIDv7 建树对账与恢复箱 · SQLite 零外库 verify/race"]
    W1["Wave 1：新建根级 frontend/ Monorepo + TanStack Start Nitro SSR + 退役旧 web/\n1:1 迁入 dokidoki design-system(#f06e8e 樱花粉)/host-ports/contracts-sdk/i18n · apps/web Node 22 SSR · deploygen/CI 升级 · 8 项前端架构守卫 · 物理删除 web/"]
    W2["Wave 2：飞书双轨多页签分屏壳层与『无后缀知识空间 × 独立物理云盘』\n左侧窄胶囊应用轨(含常驻 AI 入口) · 悬停/可折无限无后缀页面树 · 标题栏融合弹性多页签 · 左右无级分屏 · AcrylicSidePeek · Active Engine Cap=3 · 独立 Drive 与 @silurus/ooxml 单核预览"]
    W3["Wave 3：云文档结构化 Block AST、纯 Notion 零顶栏亚克力交互与双轨治理\n持久 blockId + Yjs 四路物化 · 零顶栏(镜面亚克力划词浮岛 + 全深度跨栏磁吸块手柄 + 块微浮条 + 真组件 / 面板) · 常规 0ms 直编 × 制度空间受控签出审批 · 正文红绿修订 · 受保护 Markdown 抽屉"]
    W4["Wave 4：独立高颜值收集表单三栏工作台、/form/:token Node SSR 与 console 表单治理\n共源 18 类亚克力表单控件 · 仿真设计器/复合跳题/投放海报/NPS 图表统计大盘 · 访客 CAS 附件安全上传 · /form/:token 原生 SSR 与防丢稿 · console 清退影子类型并上线表单治理"]
    W5["Wave 5：Notion × 飞书融合三层表格与『每一行记录即富文档页面』\nbitable 21 字段 8 视图查询引擎/控制栏/万行虚拟滚动/键盘选区粘贴 + 记录 Side Peek 上属性下 Yjs 协同富文档 · Univer 五语种/暗色/命令级增量协同零失焦/.xlsx 双向互转 · 内联增强表与三层互转桥"]
    W6["Wave 6：无限白板、双向思维笔记、一键沉浸演示模式与 AI-Native 双入口工作台\n白板 CAS 图片与元素级 Yjs · MindNoteStudio 大纲↔导图↔双联同屏实时互编 · 一键『▶ 演示模式 + 激光笔 & Follow Me』 · 左侧一级 AI 助手 & MCP 可视化工作台 + 行内流式 AI"]
    W7["Wave 7：全局效率生态与 Wails v3 双窗 Local-First 原生桌面端 + cli 对齐\n日历三视图 · 任务指派与 #blockId 溯源看板 · 收件箱 Side Peek 原位批复 · 18 套五语种模板 · apps/desktop-win 双窗(无边框主工作台 + 460x680 亚克力托盘) + 离线 UUIDv7 建档对账 · 物理删除 desktop-win/frontend/ · cli 对齐"]
    W8["Wave 8：Chromium/WebKit 双引擎 + Windows 双窗活体全链路走查与双审计终验\ndev-scaffold 全栈容器四角色实跑 E2E · 破坏性可移除实验 · spi-arch-auditor 与 ui-craft-reviewer 独立终审 · make doccheck 零告警"]

    W0 --> W1 --> W2
    W2 --> W3
    W2 --> W4
    W3 --> W5
    W3 --> W6
    W4 --> W7
    W5 --> W7
    W6 --> W7
    W7 --> W8
```

## 分波次核心交付与红绿准出门禁

| 波次 | 核心工程交付与同提交除旧动作 | 准出验收硬门禁 |
|---|---|---|
| **Wave 0** | 1. 后端 `domains/library/forms` 物理剔除 `quiz_exam / weighted_assessment / ScoringConfig / QuizResult` 与主观阅卷路由，纯净收敛至 `survey \| intake` 并刷新 `openapi.yaml` 与 `surface-lock.json`；<br>2. 后端 `domains/library/bitable` 补齐 21 字段 / 8 视图 OpenAPI 枚举、Go 引擎无关视图查询（筛选/排序/分组/汇总/`batch-patch`）及记录富文档房间（`bitable-record:{nodeId}:{recordId}`）生命周期深拷贝与全文检索抽取；<br>3. 后端 `domains/library/spaces` 落地客户端幂等 `clientNodeId`（UUIDv7）、`POST .../offline-mutations/reconcile` 离线建树对账与个人空间「离线冲突恢复箱」保底机制；<br>4. 校准 `testgate` 使零外库纯 Go SQLite 完整跑通全量门禁，加固 `TestContextSyncFacets`。 | Linux 零外部数据库容器下 `make vet`、`make arch-static`、`make verify`、`make race`、`make surface-check`、`make doccheck` 全绿；物理拔除 `forms` 叶冷编译可移除性实验通过。 |
| **Wave 1** | 1. 在仓库根目录创建 `frontend/` Monorepo，完整迁入并适配 `project-dokidoki/frontend` 的 `host-ports`（含 `WindowChromePort` 与 `LocalFirstVaultPort`）、`contracts-sdk`（OpenAPI + `site-config` 派生）、`i18n` 与原汁原味 `design-system`（`#f06e8e` 樱花粉默认主色、双层 `AlertModal`、触底收影、`O(1)` 水波纹、`EmojiKaomojiPicker`、`ShadingIcon`、`:lang()` CJK）；<br>2. 搭建 `frontend/apps/web`（TanStack Start + Nitro Node 22 SSR，含 `/_web/healthz`、同源代理与 `/share/:token` 防泄密 SSR 框架）与 `frontend/apps/desktop-win` 静态 SPA 构建目标；<br>3. 升级 `backend/tools/deploygen`、`deploy/web/Dockerfile`、`dev-scaffold/compose.yaml`、`.github/workflows/{backend,release}.yml`、`AGENTS.md` 与 `doccheck` 路径治理规则，**同提交整目录物理删除旧 `web/`（彻底消灭 `CompoundPrimitives.tsx` 与 `web/src/features/*`）**；<br>4. 上线卷 07 全部 7 项前端静态架构守卫（`depcruise + oxlint + eslint + tests/arch/*`）。 | `pnpm --dir frontend run verify`（契约零漂移 + 架构守卫含负向对照 + TypeScript Strict + 单元测试 + Nitro SSR 生产构建）全绿；`docker compose -f dev-scaffold/compose.yaml --profile full config --quiet` 与 `make -C backend doccheck` 零告警。 |
| **Wave 2** | 1. 落地 `packages/app-shell` 飞书双轨多页签分屏光学外壳（左侧窄胶囊应用轨含常驻一级 `AI 助手 & Agent`、可折叠/左缘悬停亚克力浮出的无限无后缀 `PageTree`、无边框标题栏融合弹性 `WorkspaceTabStrip`、左右无级拖拽 `SplitView`、`AcrylicSidePeek` 及 `Active Engine Cap = 3` 后台页签句柄热休眠调度器）；<br>2. 落地认证与个人设置域（`domains/auth-settings`，含 7 套 OKLab 鲜活色板圆形切换与 Step-Up 原位续接）；<br>3. 落地独立物理云盘域（`domains/drive` + `domains/office-preview`：纯文件夹/物理文件浏览、上传四层忽略预检、结构化配置可视化双模、`@silurus/ooxml` 单核高保真预览与一键转云套件入口，彻底不引入旧 4 套重复预览器）及 `/share/:token` 原生 Node SSR 公开分享舞台。 | 15 页签 + 左右双分屏高频切换内存与句柄零泄漏；刷新浏览器 100% 恢复页签序列、固定态与分屏比例；公开分享页 curl 直出完整 SSR HTML 且密码受限分享零标题泄漏。 |
| **Wave 3** | 1. 落地 `domains/cloud-docs`：持久 `blockId` Block AST + Yjs 真源、页头原位悬浮「图标 / 封面（`CoverAtmosphereScope`） / 属性」与实时标题联动；<br>2. 严格贯彻**纯 Notion 零顶栏画布**：实装镜面亚克力划词浮岛 `SelectionAcrylicIsland`（块型、字形、10×2 OKLCH 字色底色盘、复合双链/书签卡、划词评论、提修订、行内 AI）、全深度跨栏磁吸拖拽块手柄 `NestedBlockHandle`（拖至左右边缘自动合成分栏）、块微浮条与真 React `NodeView` `/` 斜杠面板（分栏、折叠、实时投票、跨文档同步块、智能 `@` 胶囊、原位套件内嵌块）；<br>3. 落地「常规空间 `0ms` 直编三态（含静默版本聚合与 Page Lock） × 受控制度空间显式签出草稿与审批发布」双轨状态机、正文红删绿增修订拦截、防碰撞页边评论轨、跨应用智能剪贴板、悬浮迷你刻度大纲（Mini-TOC）与右上角受保护标签 Markdown 双向抽屉。 | `zero-top-toolbar-and-pure-blocks.test.ts` 守卫全绿；双客户端并发编辑、跨栏拖拽合成、受控空间签出期间读者仍见旧正式版、在线降级毫秒级切只读、正文红绿修订采纳与受保护 Markdown 100% 无损往返测试全绿。 |
| **Wave 4** | 1. 落地 `domains/forms-studio`：共源 18 类 `dokidoki` 亚克力表单控件库、三栏可视化工作台（桌面/手机仿真设计器 + `AND/OR` 复合跳题编排器 · 投放海报/匿名限填/二维码 · `RollingNumber` 完成率与 NPS/环形/条形图表统计大盘 + `Side Peek` 答卷详情）及一键/实时多维表入表绑定；<br>2. 落地 `/form/:token` TanStack Start 原生 Node SSR 公开/内部填报页（受控访客 CAS 附件直传、单题防丢稿自动恢复、3D 校验摇头）；<br>3. `console/` 清退 `admin-api.ts` 重复手写影子类型，上线跨空间公开/内部表单治理、异常监控与一键紧急暂停/关停界面（写入 Audit v2 哈希链）。 | `/form/:token` Node SSR 首屏直出与中途刷新草稿 100% 恢复；访客越权上传与匿名身份反查防护负向测试全绿；复制表单自动获得全新空白答卷池；`console/` `pnpm run api:check && pnpm run knip && pnpm run lint && pnpm run test && pnpm run build` 全绿。 |
| **Wave 5** | 1. 落地 `domains/bitable`：亚克力 `BaseViewToolbar`、21 类精细浮层单元格（根治 `multi_select` 虚线污染）、`@tanstack/react-virtual` 万行双向虚拟滚动、活动焦点框键盘漫游 + 填充柄 + Excel 区域批量粘贴、8 大视图五语种精修（甘特拖拽改期、日历点格新建、共源表单视图、自由仪表盘），以及 **Notion 灵魂融合「记录 `Side Peek` 上半部 21 类属性 + 下半部多人 Yjs 协同富文档正文画布」**；<br>2. 落地 `domains/sheets`：Univer 五语种动态词包、`dokidoki` 明暗主题桥、**基于 Mutation Command 的增量 Yjs 协同 + 协作者彩色选区框（根治 `createWorkbook` 丢焦点与断中文输入法）**、静默自动保存及多工作表 `.xlsx/.csv` 无损双向导入导出；<br>3. 打通「云文档内联增强表 ↔ 多维表格 ↔ 在线电子表格」一键转换桥。 | 万行多维表滚动与复合筛选流畅；记录富文档正文协同、深拷贝与全文检索精准命中；双人同表不同格中文输入法组词与写公式 100% 零失焦；多工作表 `.xlsx` 公式与合并格无损往返测试全绿。 |
| **Wave 6** | 1. 落地 `domains/whiteboard`（空间新建、文档内嵌、五语种暗色、图片自动落盘 CAS、`Y.Map` 元素级增量协同）与 `domains/mindnotes` `MindNoteStudio`（子弹大纲 ↔ 多布局导图 ↔ 左大纲右导图同屏双联实时 Yjs 互编、与云文档大纲一键互转）；<br>2. 落地 `domains/presentation`：云文档、思维笔记与白板**一键「▶ 沉浸演示模式 + 樱花粉余晖激光笔 + 多人会议 `Follow Me` 视角实时跟随」**（放映中内嵌投票/图表/多维表实时可点）；<br>3. 落地 `domains/ai-agent`：左侧常驻一级「AI 助手 & Agent」工作台（跨空间 ACL 感知对话、`#blockId / recordId` 右侧快览溯源、向导式可视化 MCP 外部工具连接中心、未配模型精致五语种引导空状态）+ 文档/表单/多维表行内流式 AI。 | 白板 30 张高清截图体积平稳且受 CAS GC 保护；思维笔记大纲与导图并发互改零回声抖动；双窗口实测演示模式 `Follow Me` 翻页与激光笔同步流畅；AI 引用溯源严守阅读者 ACL 边界。 |
| **Wave 7** | 1. 落地全局效率生态：`domains/calendar-tasks`（日历月/周/议程拖拽改期、任务中心 `@` 指派与 `#blockId` 溯源看板）、`domains/inbox`（收件箱右侧 `Side Peek` 零跳走原位批复）、`domains/templates`（18 套六套件原生五语种模板与存为空间模板）；<br>2. 完成 `apps/desktop-win` + `desktop-win/` Go Wails v3 双窗二合一集成（无边框亚克力桌面主工作台窗口 + `460×680` 亚克力系统托盘同步浮窗、`.kanri.url` 双击桌面主窗页签 `0ms` 秒开、**无网飞行模式 Local-First 离线 UUIDv7 新建文档/思维笔记/白板与联网拓扑对账及离线冲突恢复箱**），**同提交整目录物理删除旧 `desktop-win/frontend/`**；<br>3. 同步更新 `cli/`（`kanri-cli`）对六大云原生节点的识别、导出与契约测试。 | Windows 下 `CGO_ENABLED=0 go test -count=1 ./...` 与双二进制静态构建全绿；飞行模式离线新建互链双文档、模拟远端删父目录后恢复联网，验证 100% 自动抢救入离线冲突恢复箱零丢稿；`cli/` 单测全绿。 |
| **Wave 8** | 1. 启动 `dev-scaffold/` 全栈容器（含 Node 22 Nitro SSR `web`、`backend`、`realtime-gateway`、`console`）执行 Chromium + WebKit 双浏览器引擎及 Windows 双窗桌面端全剧本活体走查；<br>2. 更新四端已实现功能清单（`backend/docs/plans/*-features-implemented.md`）与常驻架构规范；<br>3. 邀请只读审计伙伴 `spi-arch-auditor` 与 `ui-craft-reviewer` 开展独立终审，清零全部隐患。 | 全仓六端门禁（`backend`、`frontend`、`console`、`desktop-win`、`cli`、`dev-scaffold`）+ Playwright 双引擎 E2E + `make -C backend doccheck` `issues: 0` 一次性全绿收官。 |

## 活体端到端实跑走查剧本（零人肉找茬交付准绳）

在交付收官前，工程侧亲自以**「系统管理员 · 普通编辑协作者 · 仅预览受限成员 · 外部匿名访客 · 飞行断网桌面用户」**五类真实视角走通以下闭环，确保控制台零报错、网络零异常状态码、视觉零闪白与零 `1px` 跳动：

1. **鲜活 `dokidoki` 质感与双轨多页签分屏心流**：冷启动与刷新核验 `#ffffff / #141416` 零闪白与 `#f06e8e` 樱花粉呼吸光标 → 左侧无限无后缀页面树点 `+` `0ms` 直创云文档并挂封面验证局部 `OKLCH` 柔光 → 无顶栏画布下用划词亚克力浮岛调色、用块手柄拖至右侧边缘自动合成双栏、敲 `/` 插入实时投票与内嵌表单 → `Alt+点击` 在右分屏并排打开多维表格并点开记录在 `Side Peek` 下半部协同编写记录富文档 → 点 `▶ 演示` 开启激光笔与双窗口 `Follow Me` 视角跟随；
2. **双轨制度治理与在线权限动态吊销流**：在受控制度空间验证默认纯净阅读态 → 签出修订草稿期间用另一读者窗口验证仍见旧正式版 → 提交审批并在收件箱 `Side Peek` 原位对比块级红绿差异一键批准发布；双人同时在同一 Univer 电子表格用中文输入法打字验证零丢焦点 → 管理员后台实时降级其中一人为仅预览带水印，验证毫秒级切只读、叠放 `<WatermarkShield>` 且导出入口即时锁止；
3. **纯净表单 Node SSR、多维表流转与后台治理流**：新建含分页、复合跳题与访客附件的调研表单并绑定实时入多维表 → 无痕窗口访问 `/form/:token` 验证 Node SSR 秒出、上传附件、中途刷新草稿 100% 恢复并提交 → 查看 `RollingNumber` 统计图表大盘与多维表新增行 → 进入 `console/` 跨空间表单治理台执行紧急暂停并核验公开链接即时返回暂停页与 Audit v2 审计记录；
4. **Windows 双窗桌面端与 Local-First 极端离线对账流**：在 Windows 资源管理器双击同步盘 `.kanri.url` 验证 `kanri-desktop.exe` 无边框主窗口新页签 `0ms` 秒开 → 断开网络在知识空间内离线新建云文档 A 与思维笔记 B 并互相打 `@页面` 双链 → 另一在线管理员账号故意删除其父页面后恢复桌面端网络 → 验证对账器自动将 A 与 B 完整抢救至个人「离线冲突恢复箱」且双链依然有效、零字丢失；最后遍历切换 `zh-Hans / zh-Hant / en / ja / ko` 与浅/深双主题，核验全站及内嵌引擎零异体字、零裸英文残留。
