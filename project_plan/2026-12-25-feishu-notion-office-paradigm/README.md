# Kanri 飞书 × Notion 云原生在线办公空间与 `dokidoki` 光学器物全栈实施总契约

[← 返回专题索引](../README.md) · [仓库首页](../../README.md) · [全仓工程文档总索引](../../backend/docs/README.md)

Kanri 在既有四象限 Go 微内核、异构多存储拓扑、SHA-256 内容寻址去重、三平面权限引擎（`Teams × RBAC × 12 项细粒度 ACL`）、1C1G 纯前端高保真 Office 预览与 Windows 桌面双向同步底座之上，向**对标飞书 × Notion 的云原生可视化办公与创作空间**全面跃升。

本实施契约集基于全仓源码实证取证与十项顶层产品及架构裁定编制，在动工修改生产业务代码前锁死产品版图、底层数据真源、`dokidoki` 光学亚克力整建制换血范围、初期高频交互细节及六大跨端关系链自动门禁。

## 一、十项已锁定顶层架构与产品裁定

| 序号 | 分水岭维度 | 已锁定的权威规格边界 |
|---|---|---|
| **1** | **核心空间心智与文件仓分界** | **纯云空间优先（去后缀、去传统网盘心智）**：`web/` 主导航与空间树以无限层级嵌套的「页面 / 表单 / 多维表格 / 电子表格 / 白板 / 思维笔记」为绝对主角，彻底隐藏底层扩展名与字节体积；二进制原件、压缩包、源代码与配置文件下沉至独立的**「云盘附件区（Drive）」**，新建云原生对象点击即 `0ms` 直入无标题画布。 |
| **2** | **云文档底层数据真源** | **结构化 Block AST（持久 `blockId`）+ Yjs CRDT 唯一权威真源**：主界面彻底移除割裂的「可视化 / 分屏 / Markdown 源码」顶栏切换器，全面解放真分栏拖拽、同步块、块级深链、Yjs 相对位置划词评论、正文级修订建议与动态内嵌套件块；右上角 `⋯ 更多` 菜单保留低频**「Markdown 源码检视与双向导入抽屉」**（超 Markdown 高阶块以受保护块标签无损包裹）。 |
| **3** | **在线表单产品形态与底座** | **独立自治扩展叶 `domains/library/forms` 承载专业表单/问卷/测评系统**：空间 `+ 新建` 与文档 `/` 菜单提供一等公民「表单」，点开进入三栏可视化表单工作台（设计器 / 投放与权限 / 统计大盘与答卷明细），支持多页分节、18 类全控件（含受控访客 CAS 附件闸口）、多条件显隐跳题、考试计分/权重测评、限填与回执修改，并经窄端口与多维表格/电子表格打通数据同步。 |
| **4** | **全套可编辑办公套件版图** | **六大云原生可编辑套件死磕细节，不碰重型传统 Office 原位容器与未实现 PPT 编辑器**：空间完整提供【**云文档 Doc** · **专业表单 Form** · **多维表格 Base** · **在线电子表格 Sheet** · **无限白板 Board** · **双向可编辑思维笔记 MindNote**】六大套件；保留既有 `.pptx / .docx / .xlsx / .pdf` 1C1G `@silurus/ooxml` 高保真只读预览与 `.docx / .xlsx` 一键无损转云原生协同及导回能力。 |
| **5** | **表格体系格局与交互水位** | **飞书式三层表格并立且一键互转**：① **多维表格 Base**（补齐筛选/排序/分组/列显隐冻结/行高/底部汇总控制栏、21 类精致单元格拾取器、键盘方向键与 Excel 区域复制粘贴、万行虚拟化、8 视图五语种零裸英文）；② **电子表格 Sheet**（Univer 五语种与深浅主题联动、命令级增量 Yjs 协同根治丢焦点、静默自动保存、多 Sheet `.xlsx/.csv` 双向互转）；③ **文档内联增强表**（列宽拖拽、合并拆分、底色对齐、一键升级为多维表）。 |
| **6** | **主舞台视觉世界与器物温度** | **鲜活灵动创作者空间风（`style-luminous-acrylic-expressive`）**：90%+ 净白/曜黑无色雾主画布 + 高明度鲜活角色主色 + 柔和渐变呼吸光标 + 封面局部 `OKLCH` 双钳制氛围柔光 + 无框双层光学亚克力弹窗托盘与镜面悬浮岛 + 多剧种动效编舞 + 表情/颜文字轻社区互动温度。 |
| **7** | **姊妹仓 `dokidoki` UI/UX 全量移植** | **整建制迁入同盘姊妹仓 `project-dokidoki/frontend` 设计系统与单向包底座**：直接将 React 19 + `@base-ui/react` 50+ 光学亚克力与物理触觉原语、`host-ports`、首帧 `boot-script` 与静态架构守卫全量迁入，100% 接管所有界面，**彻底物理删除全部旧 `shadcn / Radix` 组件与 118KB `index.css`，零新旧风格混拼**。 |
| **8** | **编辑生命周期与工具栏范式** | **打开即直编三态 + 沉浸优先可钉住双轨亚克力工具栏**：有编辑权成员点开套件零点击直入可编辑态，右上角设跟手拖拽**「编辑 · 修订建议 · 阅读」**三态分段器（修订态直接在正文生成红删绿增标记供一键采纳），全程静默云端自动保存 + 智能时间窗自动聚合历史版本（`Ctrl+S` 打命名里程碑版本，审批目录自动进修订草稿分支提审）；默认无顶栏沉浸画布（镜面亚克力划词浮岛 + 全嵌套块手柄 + 真组件 `/` 面板 + 块微浮条），支持一键钉住/记忆顶部紧凑亚克力格式栏。 |
| **9** | **多文档并行工作台壳层** | **飞书桌面级内嵌多页签工作条（Workspace Tabs）+ 同屏左右并排分屏（Split View）+ 右侧亚克力快览（Side Peek）**：顶部常驻 `dokidoki` 弹性胶囊指示多页签栏（固定常驻、跟手拖拽重排、中键秒关、刷新恢复现场，后台隐藏页签自动卸载重型内核保内存），支持无级拖拽比例左右双实例对照办公与右侧快览。 |
| **10** | **跨端 UI 边界与六大关系链门禁** | **UI 换血聚焦终端用户侧（`web/` + `desktop-win/frontend/` React 19 桌面托盘全亚克力统一），后台 `console/` 保持现有样式层稳定并专注新套件治理、OpenAPI 零影子派生与五语种对齐**；全量闭合「OpenAPI 派生、五语种与内嵌引擎零裸英文 AST 守卫、云原生节点全生命周期深拷贝/回收站/检索/ZIP/桌面 `.kanri.url` 指针、三平面权限×DLP水印×审批×留存、Yjs 增量协同×离线恢复、`site/config` 热配」六条关系链。 |

## 二、全景系统架构与跨端契约拓扑

```mermaid
flowchart TB
    subgraph UserClients["终端用户双端（100% dokidoki 光学亚克力设计系统）"]
        WebShell["web/ 云办公空间壳层\n弹性多页签栏 · 左右并排分屏 · Side Peek · 无限层级页面树"]
        Suites["六大云原生可编辑套件\n云文档(.kdoc) · 专业表单(.kform) · 多维表(.kbase)\n电子表格(.ksheet) · 无限白板(.kboard) · 思维笔记(.kmind)"]
        Drive["独立云盘附件区 (/drive)\n二进制原件 · 代码配置双模 · @silurus/ooxml 单核预览与一键云化"]
        Tray["desktop-win/frontend/\nWails v3 光学亚克力同步托盘 + .kanri.url 云指针秒开"]
        WebShell --> Suites
        WebShell --> Drive
    end

    subgraph GovClients["治理与自动化端（契约零漂移同步）"]
        Console["console/ 管理控制台\n表单外链/防刷治理 · 空间与锁审计 · OpenAPI 派生 · 五语种对齐"]
        CLI["cli/ kanri-cli\nOpenAPI 对齐 · CI 文档导入导出与巡检"]
    end

    subgraph Microkernel["backend/ 纯 Go 四象限自治微内核（零跨叶直接导入）"]
        OpenAPI["聚合机器契约真源\nfinal-openapi.yaml + surface-lock.json + site-config"]
        Spaces["domains/library/spaces\n节点树 · 修订账本 · spaces.node-lifecycle-hooks@1 全生命周期槽"]
        Collab["domains/collab/{engine,comments,interactions,tasks}\nYjs 增量房间 · Block 物化器 · 相对锚点评论 · 正文修订 · 块级任务"]
        Forms["domains/library/forms（新建自治叶）\n专业问卷/测评 · 条件跳题 · 访客附件闸口 · 统计与多维表同步"]
        Bitable["domains/library/bitable\n21 类字段 · 8 大视图查询引擎 · 双向关联汇总 · 自动化"]
        Guard["domains/access/{acl,dlp,retention,accessrequests}\n三平面鉴权 · 动态水印/高密栅格 · Step-Up · 法务留存"]
    end

    UserClients --> OpenAPI
    GovClients --> OpenAPI
    OpenAPI --> Spaces & Collab & Forms & Bitable & Guard
```

## 三、分卷契约目录

| 卷号与文档 | 职责边界 | 核心契约交付物 |
|---|---|---|
| **卷 01**：[全仓实证病灶 X 光审计与旧遗产清退台账](01-codebase-xray-and-retirement-ledger.md) | 源码取证与除旧 | 伪实现与占位符病灶清单、全仓裸英文漏网点、前后端枚举/影子 DTO 漂移点、绑定波次的物理删除台账。 |
| **卷 02**：[`dokidoki` 设计系统整建制迁入与多页签分屏壳层](02-dokidoki-design-system-and-workspace-shell.md) | `web/` & `desktop-win/frontend/` 底座 | `project-dokidoki/frontend` 50+ 原语与单向包移植清单、云空间去后缀页面树、独立云盘区、多页签 + 左右分屏 + Side Peek 与内存句柄预算。 |
| **卷 03**：[云文档结构化 Block AST 真源、三态直编与亚克力工具栏](03-cloud-docs-block-ast-and-acrylic-toolbars.md) | 云文档（Doc）与协同审阅 | 带 `blockId` 的 Block Schema、打开即直编三态与版本聚合、镜面亚克力气泡岛/全嵌套块手柄/真组件 `/` 面板、正文级修订建议、受保护标签 Markdown 互转抽屉。 |
| **卷 04**：[独立专业表单与测评引擎及三栏可视化工作台](04-standalone-forms-engine-and-studio.md) | `domains/library/forms` & 表单工作台 | 独立表单后端持久化与 OpenAPI 契约、18 类控件与访客 CAS 附件安全闸口、多条件跳题与测评计分、统计图表大盘及向多维表联动。 |
| **卷 05**：[飞书级三层表格体系（多维表 × 电子表格 × 内联表）](05-three-tier-tables-base-sheet-and-inline.md) | Base · Sheet · 文档内联表 | 多维表视图控制栏/21 类单元格控件/键盘选区粘贴/万行虚拟化、Univer 五语种与命令级增量 Yjs 协同/`.xlsx` 双向互转、三层表格一键转换桥。 |
| **卷 06**：[无限白板、双向思维笔记与 12 项初期必杀直觉细节](06-whiteboard-mindnotes-and-initial-user-delights.md) | Board · MindNote · 全局小巧体验 | 白板元素级 Yjs 增量协同与 CAS 图片落盘、大纲 ↔ 导图实时双向互编思维笔记、智能剪贴板、日历三视图、任务指派、收件箱快览、六套件五语模板中心。 |
| **卷 07**：[六大跨端关系链契约全量对齐与自动化静态门禁](07-six-relational-contract-chains-and-guards.md) | 全栈一致性与防回潮守卫 | OpenAPI 零影子链、五语种与内嵌引擎零裸英文 AST 守卫、云原生节点深拷贝/回收站/检索/ZIP/桌面 `.kanri.url` 全生命周期槽、权限水印合规链。 |
| **卷 08**：[分波次实施路线（Wave 0–Wave 7）与四环实跑验收](08-phased-waves-and-verification-closure.md) | 执行编排与准出门禁 | 在途 `collab/engine` 改动无损收口、8 大独立可编译可回退波次、破坏性可移除实验、双引擎浏览器端到端活体走查与双只读审计伙伴终审。 |
