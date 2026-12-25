# 卷 05：飞书级三层表格体系（多维表格 Base × 在线电子表格 Sheet × 文档内联表）

[← 上一卷：独立专业表单与测评工作台](04-standalone-forms-engine-and-studio.md) · [返回总契约](README.md) · [下一卷：白板、思维笔记与初期直觉细节 →](06-whiteboard-mindnotes-and-initial-user-delights.md)

围绕结构化业务协作、自由公式排表与文档内轻量排表三类高频场景，确立**「多维表格 Base + 在线电子表格 Sheet + 云文档内联增强表」三层并立且一键双向互转**的表格体系，逐项根治现有代码中的焦点丢失、裸英文泄漏、粗糙单元格控件与契约漂移问题。

## 一、第一层：多维表格 Kanri Base（`domains/library/bitable` 深度精进）

### 1. 前后端机器契约全量对齐与视图查询引擎

1. **消除 OpenAPI 枚举失配**：
   - 同步刷新 `backend/extensions/domains/library/bitable/openapi.yaml`、`README.md` 与 `surface-lock.json`：完整声明全部 **21 类字段枚举**（含 `created_at`、`updated_at`、`created_by`、`auto_number`、`relation`、`rollup`、`lookup`、`formula`）与全部 **8 类视图枚举**（`grid`、`kanban`、`timeline`、`calendar`、`gallery`、`list`、`form`、`dashboard`）；
2. **结构化视图配置（`BitableViewConfig`）强类型化与服务端引擎无关求值**：
   - 将原本松散的 `config: map[string]any` 规范化为强类型结构：`filterGroup`（支持 `AND / OR` 嵌套的 16 种类型感知比较符，如包含、为空、早于、属于当前登录用户）、`sorts`（多列升降序优先级栈）、`groupBy`（最多两级折叠分组及空组显隐）、`hiddenFieldIds`、`columnOrder`、`frozenColumnCount`、`rowHeight`（`"compact" | "medium" | "tall" | "extra_tall"`）、`aggregations`（每列底部汇总函数：`count_all / count_values / count_empty / percent_checked / sum / avg / min / max`）与看板/画廊封面字段绑定；
   - 在 `domains/library/bitable/internal/store` 的 Go 业务层基于 `tableId` 索引执行引擎无关（SQLite / PostgreSQL / MongoDB 行为 100% 一致）的公式/汇总计算、筛选、多列排序、分组聚合与分页切片，返回单页窗口与各分组精确汇总值。

### 2. 飞书级视图控制栏、21 类精细单元格与电子表级键盘流

- **亚克力视图控制工具栏（`BaseViewToolbar`）**：
  - 顶部视图页签栏搭载 `dokidoki` 弹性指示条与右键复制/重命名/锁定视图；下方紧凑等高摆放**「字段管理（拖拽排序与显隐开关）· 筛选器（高亮激活条件数角标）· 排序器 · 分组器 · 行高切换 · 首列冻结 · 查找 · 自动化规则 · 导入/导出」**亚克力浮层触发器；
- **彻底重塑 21 类单元格渲染与原位浮层编辑器**：
  - **多选与单选（`multi_select / single_select`）**：静息态仅清爽展示已选中的 OKLCH 柔和彩色胶囊（超宽自动折叠 `+N`），**彻底废除将未选选项以虚线胶囊塞满每一行单元格的旧写法**；激活编辑时弹出带拼音/模糊过滤、颜色选择与回车直接新建选项的镜面亚克力浮层；
  - **人员（`person`）**：点击展开组织架构模糊检索浮窗（支持多选员工与悬停 `EmployeeProfileCard` 名片）；
  - **附件（`attachment`）**：单元格内展示精致微缩图叠卡，支持直接把本地图片/文件拖入任意单元格完成 CAS 秒传，点击直开 `Lightbox` 画廊预览；
  - **双向关联、查找引用与汇总（`relation / lookup / rollup`）**：点击弹出跨表记录搜索关联面板（实时展示目标表主字段与关键摘要胶囊，点击已关联胶囊直接滑出右侧 `Side Peek` 查看关联记录详情页）；
  - **进度、评分、日期与公式**：进度条支持单元格内直接跟手拖拽滑轨调百分比；日期接入五语种 `DateTimePicker`（含截止逾期柔和珊瑚红提示）；公式编辑器提供字段 `{字段名}` 与函数语法高亮自动补全及循环引用实时诊断；
- **电子表级键盘导航、虚拟化与 Excel 区域复制粘贴**：
  - 基于 `@tanstack/react-virtual` 实现纵向万行 + 横向多列双向虚拟滚动，底部常驻等宽（`tabular-nums`）实时汇总栏；
  - 完整实现**活动焦点框（Active Cell Cursor）**：`↑ ↓ ← →`、`Tab / Shift+Tab`、`Enter`（进入编辑或下移一行）、`Esc`（撤销当前格草稿）、`Space`（切换复选框或展开记录 Side Peek）、`Shift + 方向键 / 指针拖选` 矩形多格选区、选区右下角**拖拽填充柄（Fill Handle）**批量向下填充，以及与 Excel / Google Sheets / 电子表格 Sheet 双向兼容的 `TSV / HTML Table` 多行多列剪贴板批量粘贴（自动匹配字段类型转换并在单次批量接口 `POST .../records/batch-patch` 中乐观提交 + `Ctrl+Z` 整批撤销）；
- **8 大视图全量五语种与交互补完**：
  - 清零 `BitableTimelineView`、`BitableCalendarView`、`BitableGalleryView`、`BitableDashboardView` 中全部硬编码英文（`Today`、`Sun..Sat`、`Timeline`、`+N more`）；时间线/甘特图支持直接在时间轴拖拽条块边缘调整起止日期；日历视图支持点击空白日期格直接新建带该日期的记录并跨日拖拽改期；仪表盘升级支持柱状图、折线趋势图、环形占比图与数字 KPI 卡片自由组合。

## 二、第二层：在线电子表格 Sheet（Univer 五语种、增量协同与 `.xlsx` 闭环）

针对 `web/src/features/sheets/OnlineSpreadsheetView.tsx` 开展四项底层外科手术：

1. **五语种动态挂载与明暗画布无缝桥接**：
   - 按当前激活界面语言动态按需导入 Univer 对应语言包（`zh-CN`、`zh-TW`、`en-US`、`ja-JP`、`ko-KR`），使顶部公式函数提示、右键菜单、格式面板 100% 与全站五语种对齐；
   - 联动 `dokidoki` 浅/深主题状态实时切换 Univer `darkMode` 与画布网格线/选区主题色令牌，消除暗色模式下刺眼的白底表格孤岛。
2. **废弃 `createWorkbook` 整表重建，落地命令级增量 Yjs 协同与协作者选区感知**：
   - **根因熔断**：严禁在协同回调中调用 `univerAPI.createWorkbook(parsed)` 销毁当前工作簿实例；
   - **增量协同架构**：将工作簿持久化在 `Y.Map("univerMeta")`（工作表顺序与初始化快照基线）+ `Y.Array("univerOps")`（带单调序号与客户端 Origin 标记的 Univer Mutation Command 增量操作流，后台达阈值时由服务端/主客户端安全合并快照基线）；
   - 远端收到增量操作时仅重放差量 Mutation，**本地用户正在编辑的单元格焦点、公式栏光标与中文输入法（IME）组词状态 100% 零打断**；同时通过 Yjs `Awareness` 广播各自当前激活的工作表与单元格选区坐标，在画布上渲染协作者专属色彩边框与姓名小旗标。
3. **静默自动保存、快捷键与历史版本预览**：
   - 移除原本只能手工点击保存的孤立机制，接入防抖静默自动落盘 + `Ctrl/Cmd + S` 显式创建历史版本快照，并在历史版本抽屉支持任意旧版本电子表格只读交互预览与一键回滚。
4. **全工作簿多 Sheet `.xlsx / .csv` 无损双向导入导出**：
   - 支持直接将 `.xlsx` 工作簿（多工作表、公式表达式、合并单元格、列宽行高、数字格式与基础字色底色）无损导入为在线电子表格，或将当前在线电子表格全工作簿一键导出为标准 `.xlsx` 及按指定工作表导出 `.csv`。

## 三、第三层：云文档内联增强表与三层表格一键互转桥

```mermaid
flowchart LR
    Inline["云文档内联增强表\n列宽拖拽 · 多格合并拆分\n10色底色 · 表头行列锁定 · 排序"] -- "一键升级为多维表格\n（自动推断列类型并原位转为内嵌视图）" --> Base["多维表格 (Kanri Base)\n21 类强类型字段 · 8 大视图\n双向关联汇总 · 自动化与表单联动"]
    Base <-- "按表一键互转\n（保留表头、类型格式化值与多页签）" --> Sheet["在线电子表格 (Univer Sheet)\n自由 A1 网格 · 数百内置公式\n多工作表 · .xlsx/.csv 无损往返"]
    Sheet -- "复制选区智能粘贴" --> Inline
```

- 云文档内联表格重构 `TableContextControls`：新增列边缘悬停拖拽调宽线、多单元格框选后的亚克力浮动工具条（合并单元格、拆分单元格、10 色柔和单元格背景底色、左/中/右文字对齐、按当前列快速升降序排列、设为标题行/标题列），并在表右上角提供**「升级为多维表格」**一键动作——自动创建同空间多维表节点、推断日期/数字/单选列并将原静态表格无缝替换为实时可交互的多维表内嵌块。
