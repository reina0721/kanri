# 卷 08：分波次实施路线（Wave 0–Wave 7）与四环实跑验收门禁

[← 上一卷：六大跨端关系链契约与静态门禁](07-six-relational-contract-chains-and-guards.md) · [返回总契约](README.md)

为确保如此大规模的全栈升维既彻底不留死角，又在每一步都可独立编译、可测试、可回退、同波次净退旧代码，整体工程按 **8 个有向无环实施波次（Wave 0 – Wave 7）** 推进。所有构建、测试与热重载联调严格遵循根级 `AGENTS.md` 在 Linux / WSL / 容器环境内执行（仅 `desktop-win/` Win32 原生编译单测在 Windows 环境执行）。

## 一、在途工作树上下文保护约定

当前主工作树已存在围绕 `backend/extensions/domains/{collab/engine,library/locks,site/runtimeconfig}`、`web/src/features/{collab,editor,workspace}` 及 `.agents/` 认知体系的在途演进改动（已完成 `Y.XmlFragment("blocks") + Y.Map("pageMeta")` 初期接缝与签出锁协同加固）。启动实施时：
- **严禁粗暴 `git reset` 丢弃在途工作**：在 **Wave 0** 首步即对当前工作树在途协同改动完成静态门禁与单测核验，将其无损纳入结构化云文档底座，不另开脱离当前未提交上下文的孤岛分支。

## 二、八大实施波次编排（Wave 0 – Wave 7）

```mermaid
flowchart TB
    W0["Wave 0：在途协同基线收口 + 后端全生命周期扩展槽与零外库验证底座\ncollab/engine 基线合流 · spaces.node-lifecycle-hooks@1 · SQLite 零外库 verify/race · TestContextSyncFacets"]
    W1["Wave 1：dokidoki 光学亚克力设计系统整建制迁入与旧 UI 彻底清退\n迁入 design-system(50+ 原语)/host-ports/boot-script · 物理删除 shadcn/118KB index.css/26KB types.ts · 7 项前端 arch 守卫"]
    W2["Wave 2：纯云空间去后缀架构、独立云盘区与多页签分屏工作台壳层\n无限层级无后缀 Page Tree · 零弹窗直创 · 弹性多页签栏 · 左右无级分屏 Split View · Side Peek · 后台页签句柄休眠"]
    W3["Wave 3：云文档结构化 Block AST 真源、三态直编、亚克力工具栏与正文级审阅\n持久 blockId · 打开即直编(编辑/修订/阅读) · 静默保存与版本聚合 · 亚克力气泡岛/全嵌套块手柄/真组件斜杠块 · 红绿正文修订 · Markdown 互转抽屉"]
    W4["Wave 4：独立专业表单与测评系统全栈闭环\n新建 domains/library/forms · 18 类精致控件 · 访客安全 CAS 附件闸口 · 条件跳题与考试测评 · 三栏工作台与统计大盘 · console 表单治理对齐"]
    W5["Wave 5：飞书级三层表格深水区打磨与一键互转\nbitable 21 字段 8 视图契约对齐 + 视图控制栏 + 万行虚拟滚动 + 键盘选区粘贴 · Univer 五语种/暗色/命令级增量 Yjs 协同/.xlsx 双向互转 · 内联增强表"]
    W6["Wave 6：无限白板、双向可编辑思维笔记与 1C1G Office 单核收敛\n白板新建入口/五语种暗色/CAS 图片落盘/元素级 Yjs 增量协同 · 思维笔记大纲↔导图实时互编 · @silurus/ooxml 单核预览清退旧组件"]
    W7["Wave 7：全局效率生态、桌面亚克力托盘同步与双引擎活体终验\n日历三视图 · 任务指派与看板 · 收件箱 Side Peek 批复 · 六套件五语种模板中心 · desktop-win 亚克力托盘与 .kanri.url 全后缀云指针 · 全仓零裸英文与 E2E 终审"]

    W0 --> W1
    W1 --> W2
    W2 --> W3
    W0 --> W4
    W2 --> W4
    W2 --> W5
    W3 --> W5
    W2 --> W6
    W3 --> W7
    W4 --> W7
    W5 --> W7
    W6 --> W7
```

### 各波次核心交付与准出硬指标

| 波次 | 核心工程交付 | 准出红绿验收门禁 |
|---|---|---|
| **Wave 0** | 1. 收口并验证在途 `collab/engine` 与 `library/locks` 协同改动；<br>2. 在 `domains/library/spaces` 抽出 `spaces.node-lifecycle-hooks@1`（深拷贝/回收站/彻底清除/检索抽取/ZIP 快照序列化）并扩展 `.kdoc/.kform/.kbase/.ksheet/.kboard/.kmind` 子页宿主与同步指针元数据；<br>3. 解耦 `testgate` 使 `make verify` / `make race` 在零 Docker 纯 Go SQLite 下全量跑通，新实例默认启用 `jobs.db` 第四库隔离，落地 `TestContextSyncFacets`。 | Linux 下零外部数据库环境变量跑通 `make vet`、`make test-l1`、`make verify`、`make race`、`make surface-check`、`make doccheck`。 |
| **Wave 1** | 1. 从 `project-dokidoki/frontend` 整建制迁入 `packages/{design-system,host-ports,i18n}`、首字节 Zero-FOUC `boot-script` 与五语种 `:lang()` CJK 字族；<br>2. 建立 `packages/contracts-sdk` 全量 OpenAPI 派生层，按业务域拆分 488 KB 单包词典；<br>3. 全站基础控件切换至 `dokidoki` 光学亚克力原语，**同提交物理删除 `components/ui/*`、`118KB index.css`、`components.json` 与 `26KB lib/api/types.ts`**；<br>4. 上线 7 项 `web/tests/arch/*`（含零裸英文 AST 守卫与旧组件净退守卫）。 | `pnpm run api:check`、`pnpm run arch:check`（7 项负向红灯对照全部通过）、`pnpm run lint`、`pnpm run test`、`pnpm run build` 全绿；双主题刷新首帧零闪白。 |
| **Wave 2** | 1. 落地纯云空间去后缀侧边导轨与无限层级 `PageTree`（悬停 `+` `0ms` 无弹窗直创六大套件、拖拽重排与移入父页）；<br>2. 拆分独立「云盘附件区（`/drive`）」承接二进制文件、压缩包与工程代码/配置双模编辑；<br>3. 落地 `WorkspaceTabStrip`（弹性胶囊多页签、Pin 固定、拖拽、中键关、现场恢复）、左右无级拖拽 `SplitView`、`AcrylicSidePeek` 及后台隐藏页签确定性 `destroy()` 内存预算调度器。 | 十页签 + 左右双分屏连续切换压测零内存泄漏、零句柄残留；刷新浏览器 100% 恢复多页签与分屏现场。 |
| **Wave 3** | 1. 落地云文档持久 `blockId` Block AST + Yjs 真源、页头原位「图标 / 封面（`CoverAtmosphereScope`） / 说明」与服务端四路物化（CAS 快照、全文检索、块级双链、`blockId` 待办任务同步）；<br>2. 落地打开即直编三态（`编辑 · 修订建议 · 阅读`）、静默保存与时间窗版本聚合、审批目录草稿修订分支；<br>3. 落地镜面亚克力划词浮岛（含 10 色字色/底色、划词评论、提修订、AI）、全嵌套块手柄（支持拖至左右边缘自动合成分栏）、真组件级 `/` 斜杠高阶块（分栏、折叠、实时投票、跨文档同步块、智能 `@` 胶囊、原位内嵌套件）、可钉住顶栏、正文红绿修订建议、跨应用智能粘贴与右上角受保护标签 Markdown 互转抽屉；**物理删除 61 KB 双旧工具栏与 77 KB 旧 `DocumentView.tsx`**。 | 双客户端并发编辑、分栏拖拽、内嵌套件跨节点无权防窥探、在线中途降级权限毫秒级切只读、修订建议一键采纳与受保护 Markdown 100% 无损往返测试全绿。 |
| **Wave 4** | 1. 新建后端自治叶 `domains/library/forms`（6 张 `ds:` 集合、多页分节、多条件显隐跳题、考试计分/权重测评、防刷限填、受控访客 CAS 附件令牌 + ClamAV/DLP 闸口、`blobs.uses` GC 保护、向多维表同步、OpenAPI + README + 五语种）；<br>2. 落地前端三栏亚克力表单工作台（18 类全控件、桌面/手机实时预览、统计图表大盘与主观题批改）与防丢稿公开填报页（`/form/:token`）；<br>3. `console/` 同步生成 OpenAPI 类型并接入跨空间公开/内部表单治理、紧急关停与审计视图。 | 物理拔除 `forms` 叶冷构建可移除性实验通过；考试模式未交卷响应体零答案泄漏断言、访客恶意越权附件探测拦截、节点复制生成独立空答卷池深拷贝测试全绿。 |
| **Wave 5** | 1. `domains/library/bitable` 补齐 21 字段 8 视图 OpenAPI 契约与 Go 层引擎无关视图查询（筛选/排序/分组/汇总）；前端落地 `BaseViewToolbar`、21 类精致浮层单元格（根治 `multi_select` 虚线堆叠）、万行双向虚拟滚动、活动焦点框键盘漫游、填充柄与 Excel 区域批量粘贴及 8 视图零裸英文；<br>2. Univer 电子表格接入五语种动态词包、深浅主题桥、**基于 Mutation Command 的增量 Yjs 协同与协作者彩色选区框（零焦点丢失）**、静默自动保存及多 Sheet `.xlsx/.csv` 双向互转；<br>3. 落地云文档内联增强表（列宽拖拽/合并/底色）与「内联表 ↔ 多维表 ↔ 电子表格」一键转换桥。 | 万行多维表滚动与筛选帧率平稳；双人同时在同一工作表不同单元格用中文输入法组词与写公式 100% 零失焦；多 Sheet `.xlsx` 导入导出公式与合并格保真测试全绿。 |
| **Wave 6** | 1. 无限白板补齐空间新建入口、文档内嵌、五语种与暗色同步、拖入图片转存后端 CAS（防 Base64 膨胀）、按元素 ID 的 `Y.Map` 增量协同、激光笔与导出 `PNG/SVG`；<br>2. 落地双向可编辑思维笔记 `MindNoteStudio`（`.kmind`：子弹大纲 ↔ 多布局思维导图 ↔ 双联同屏实时互编、`Tab/Enter` 极速建分支、与云文档标题大纲双向转换）；<br>3. 收敛云盘 Office 只读预览至 `@silurus/ooxml` 单核全视口舞台 + 一键转云文档/在线表格，**物理删除 4 个旧重复 Office 预览组件与旧只读 `MindNotesView.tsx`**。 | 白板 30 张高清截图体积与内存平稳且孤儿 GC 安全保护；思维笔记大纲与导图并发互改零循环抖动；1C1G 内存预算与卸载 `destroy()` 断言全绿。 |
| **Wave 7** | 1. 升级全空间日历（月/周/议程三视图 + 点击新建 + 拖拽改期）、任务中心（`@` 指派 + 列表/看板 + `#blockId` 溯源）、收件箱（右侧 `Side Peek` 原位批复）与 18 套六大套件五语种模板中心（含存为空间模板）；<br>2. `desktop-win/frontend/` 换装 `dokidoki` 轻量亚克力托盘 UI，同步扩展 `desktop-win` 与 `cli` 对全部六类云原生资产 `.kanri.url` 只读云指针与契约校验；<br>3. 全仓执行活体容器端到端走查，并邀请 `spi-arch-auditor` 与 `ui-craft-reviewer` 完成独立终审。 | `backend`、`web`、`console`、`desktop-win`、`cli`、`dev-scaffold` 全套门禁 + Chromium / WebKit 双浏览器引擎实跑 E2E + `make doccheck` `0` 告警圆满收官。 |

## 三、活体端到端走查清单（杜绝“单测绿但用起来别扭”）

在每个用户可见波次合流前，必须在 `dev-scaffold/` 真实运行实例上以「管理员 + 普通协作者 + 仅预览受限成员 + 匿名外部填表访客」四类真实身份完整走通以下链路，确认浏览器控制台零异常、网络请求零 404/500、视觉零闪白跳动：

1. **零阻力创作与多任务同屏流**：侧栏一键直创无标题云文档 → 页头加封面（核验局部 `OKLCH` 氛围光不染脏白底）→ `/` 插入分栏、投票、内嵌表单与多维表 → `Alt+点击` 在右侧并排分屏同时打开思维笔记与电子表格 → 拖拽调整顶栏工作页签 → 刷新页面验证完整现场还原；
2. **多人并发与权限动态收紧流**：双浏览器窗口同时在同一云文档、同一 Univer 电子表格与同一白板内用中文输入法打字绘图（验证零丢焦点、零串行覆盖）→ 窗口 A 切入 `修订建议` 态增删段落，窗口 B 原位一键采纳 → 管理员后台实时将窗口 A 降级为仅在线预览带水印（验证窗口 A 毫秒级切只读、挂载 `<WatermarkShield>` 且导出按钮即时锁止）；
3. **专业表单全周期流**：创建含分页、条件跳题、考试赋分与附件上传题的专业表单 → 开启匿名/内部收集并在无痕窗口答题上传附件、中途刷新验证草稿自动恢复 → 提交后查看自动判分与统计大盘图表 → 一键同步至多维表格并在看板视图拖拽流转 → 后台 `console/` 审计并测试紧急暂停该表单外链；
4. **节点全生命周期与五语种巡检流**：对含数据的云文档、专业表单、多维表格、电子表格、白板、思维笔记逐一执行「复制副本（验证深拷贝且表单答卷清零隔离）→ 打包下载目录 ZIP（验证导出可读 `.md/.xlsx/.svg`）→ 全文检索 `Ctrl+K` 命中内部题目/单元格/导图节点 → 移入回收站并点 Toast 一键撤销 → Windows 同步盘验证 `.kanri.url` 云指针双击直达」，并逐一切换 `zh-Hans / zh-Hant / ja / ko / en` 与浅/深双主题核验零异体字、零裸英文残留。
