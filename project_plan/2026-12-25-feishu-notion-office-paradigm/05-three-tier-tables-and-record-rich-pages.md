# 卷 05：Notion × 飞书融合三层表格体系与「每一行记录即富文档页面」

[← 上一卷：独立高颜值收集表单与三栏工作台](04-standalone-forms-studio-and-intake-engine.md) · [返回总契约](README.md) · [下一卷：白板、思维笔记、演示模式、AI 与初期细节 →](06-whiteboard-mindnotes-presentation-ai-and-delights.md)

Kanri 构建**「多维表格 Base（`.kbase`）+ 在线电子表格 Sheet（`.ksheet`）+ 云文档内联增强表」三层并立且一键双向互转**的表格矩阵，并在多维表格中深度融合**飞书多维表的 21 类强计算字段 / 8 大业务视图**与 **Notion 数据库「每一行记录原生自带多人协同富文档页面」**的灵魂架构。

## 第一层：多维表格 Kanri Base（`domains/library/bitable` + `packages/domains/bitable`）

### 1. Notion 灵魂融合——「每一行记录即多人协同富文档页面」

打破传统表格行只能塞短文本字段的束缚，让项目管理每一张需求卡、Bug 库每一条缺陷、CRM 每一位客户记录本身就是一篇完整的云文档：

```mermaid
flowchart TB
    subgraph RecordSidePeek["多维表格记录展开态（右侧镜面亚克力 AcrylicSidePeek / 一键放大为独立页签）"]
        Header["页头区：记录 Emoji/图标 + 主字段大标题（实时同步表格首列） + 视图上下条快捷切换按钮"]
        Props["上半部：21 类强类型结构化属性面板\n状态胶囊 · 负责人拾取器 · 截止日期 · 进度拖拽条 · 公式计算值 · 双向关联记录胶囊（点击叠层快览）"]
        DocCanvas["下半部：原生云文档富正文画布（共享 cloud-docs 零顶栏引擎）\n独立 Yjs 房间（roomKey = bitable-record:{nodeId}:{recordId}）\n完整支持 / 斜杠块、分栏、代码块、图片 CAS 上传、任务复选框与多人呼吸光标协同"]
        Activity["侧边/底部折叠流：字段变更审计轨迹 + 带 EmojiKaomojiPicker 颜文字的记录评论流"]
        Header --> Props --> DocCanvas --> Activity
    end
```

- **后端与全生命周期穿透（`domains/library/bitable` + `domains/collab/engine`）**：
  - `BaseRecord` 新增 `hasDocBody: bool`、`docPreviewSnippet: string` 与 `docUpdatedAt: int64` 元数据；网格首列主标题旁在 `hasDocBody == true` 时显示精致的微文档图标提示该行内含详细正文；
  - 记录富正文复用 `collab/engine` 的 Block AST + Yjs 持久化机制，鉴权统一绑定所属多维表节点的实时 ACL（及行级权限策略）；
  - **生命周期零遗漏**：复制多维表格节点（含记录深拷贝）时，同步克隆每条记录挂载的富文档 Block AST（自动重映射内部 `blockId`）；删除记录或硬删除多维表时，级联释放对应记录文档房间与独占 CAS 图片引用；全文检索 `ExtractIndexableText` 同步抽取每条记录的字段文本与下方富文档正文，搜索命中点击直接在表格右侧滑出该记录 `Side Peek` 并高亮对应块！

### 2. 21 类字段 × 8 大视图机器契约与服务端查询引擎

1. **OpenAPI 零漂移补全**：
   - 更新 `backend/extensions/domains/library/bitable/openapi.yaml` 与 `surface-lock.json`，锁死全部 **21 类字段枚举**（`text / number / single_select / multi_select / date / checkbox / person / url / email / phone / attachment / rating / progress / formula / relation / rollup / lookup / created_at / updated_at / created_by / auto_number`）与全部 **8 类视图枚举**（`grid / kanban / timeline / calendar / gallery / list / form / dashboard`）；
2. **强类型视图查询配置（`BitableViewConfig`）与引擎无关求值**：
   - 规范化 `filterGroup`（支持 `AND / OR` 嵌套的 16 类类型感知比较符，含「包含当前登录人」「早于今天」「为空」）、`sorts`（多列优先级升降序栈）、`groupBy`（最多两级折叠分组）、`hiddenFieldIds`、`columnOrder`、`frozenColumnCount`、`rowHeight`（紧凑 / 标准 / 高 / 超高四档）与 `aggregations`（每列底部汇总函数：`计数 / 已填数 / 未填占比 / 求和 / 均值 / 最大最小`）；
   - Go 存储层在 `tableId` 范围执行跨 SQLite / PostgreSQL / MongoDB 行为 100% 一致的公式/汇总求值、过滤排序、分组切片与汇总统计，并提供批量补丁端点 `POST .../records/batch-patch` 支撑框选粘贴与拖拽填充原子落库。

### 3. 亚克力视图控制栏、21 类精细单元格与电子表级键盘手感

- **视图控制栏（`BaseViewToolbar`）**：顶部 `dokidoki` 非对称弹性视图页签栏 + 下方等高对齐的「字段显隐与拖拽排序 · 筛选器（激活条件樱花粉计数角标）· 排序器 · 分组器 · 行高 · 冻结列 · 表内查找 · 自动化规则 · 导入导出」镜面亚克力浮层触发器；
- **21 类单元格精细重塑**：
  - `single_select / multi_select`：静息态仅展示已选中的柔和 `OKLCH` 胶囊（超宽收拢 `+N`），**彻底铲除将未选选项以虚线胶囊塞满单元格的视觉噪音**；点击展开支持拼音过滤、换色与回车直创选项的亚克力浮层；
  - `person`：支持员工名片悬停预览与多选组织检索；`attachment`：支持直接把本地图片/文件拖入单元格秒传 CAS 并点击直开 `Lightbox`；`relation / lookup / rollup`：点击搜索跨表记录，点已关联胶囊直接在 `Side Peek` 叠层预览目标记录；`progress`：单元格内直接跟手拖拽进度滑块；`formula`：带 `{字段}` 自动补全与循环引用即时诊断的编辑器；
- **万行双向虚拟滚动与 Excel 级键盘流**：
  - 基于 `@tanstack/react-virtual` 实现万行纵向 + 多列横向丝滑虚拟滚动（数据网格内辅以极低对比度光学微界线，底部常驻 `tabular-nums` 汇总条）；
  - 完整实现**活动焦点框（Active Cell Cursor）**：方向键、`Tab / Shift+Tab`、`Enter`、`Esc`、`Space`（打开当前行富文档 `Side Peek`）、`Shift + 方向键 / 指针框选` 矩形选区、右下角**拖拽填充柄（Fill Handle）**向下规律填充，以及与 Excel / Univer Sheet 双向兼容的 `TSV / HTML` 多行多列剪贴板粘贴（自动按列类型解析 + `Ctrl+Z` 整批撤销）；
- **8 大视图全五语种精修**：清零甘特时间线、日历、画廊与仪表盘全部硬编码英文（`Timeline`、`Today`、`Sun..Sat`、`+N more`）；时间线支持直接拖拽条块两端改起止日期；日历视图支持点空白日新建记录与跨日拖拽；表单视图共源复用卷 04 的 18 类亚克力表单控件；仪表盘支持柱状、折线、环形图与翻牌 KPI 卡片自由拼装。

## 第二层：在线电子表格 Sheet（Univer 五语种、命令级增量协同与 `.xlsx` 闭环）

在 `packages/domains/sheets` 对 Univer 内核实施四项根治改造：

1. **五语种词包动态加载与 `dokidoki` 明暗主题桥**：
   - 跟随界面语言按需动态注入 Univer 语言包（`zh-CN / zh-TW / en-US / ja-JP / ko-KR`），使菜单、右键、公式函数提示 100% 本地化；
   - 联动浅/深画布与当前主题主色（如樱花粉选区高亮框）实时同步 Univer `darkMode` 令牌，消除暗色模式下的刺眼白块。
2. **根治 `createWorkbook` 全表销毁丢焦点——落地 Mutation Command 增量 Yjs 协同**：
   - **彻底废除远端回调重建工作簿实例的旧代码**；
   - 采用 `Y.Map("univerBaseline")`（周期压缩基线快照）+ `Y.Array("univerMutations")`（携带客户端 Origin 与单调序号的 Univer 命令差量流）；远端到达时仅重放差量 Mutation，**本地正在打字的单元格焦点、公式栏选区与中日韩输入法（IME）组词态 100% 零打断**；
   - 经 Yjs `Awareness` 实时广播各协作者所在工作表与激活单元格选区，在网格上绘制协作者彩色选区框与姓名小旗标。
3. **静默自动保存与历史版本交互式预览**：接入防抖静默云端保存 + 空闲窗口版本聚合 + `Ctrl/Cmd + S` 里程碑快照，历史版本抽屉支持在弹窗内只读交互切换旧版各工作表并一键回滚。
4. **全工作簿多 Sheet `.xlsx / .csv` 无损双向导入导出**：完整保留多工作表结构、公式表达式、合并单元格、列宽行高、数字格式与单元格色彩。

## 第三层：云文档内联增强表与三层表格一键转换桥

```mermaid
flowchart LR
    Inline["云文档内联增强表\n列边缘拖拽调宽 · 框选微浮条合并/拆分\n10色底色 · 标题行列锁定 · 快速排序"] -- "右上角微浮条『升级为多维表格』\n自动推断列类型并原位替换为可交互内嵌视图" --> Base["多维表格 (Kanri Base)\n21 类强计算字段 · 8 大视图\n每行记录自带 Yjs 协同富文档页面"]
    Base <-- "一键互转\n（保留表头、格式化值与多工作表映射）" --> Sheet["在线电子表格 (Univer Sheet)\n自由 A1 网格 · 数百内置公式\n命令级增量协同 · .xlsx/.csv 无损往返"]
    Sheet -- "复制区域智能贴入文档" --> Inline
```
