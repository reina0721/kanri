# 卷 02：`dokidoki` 设计系统整建制迁入、纯云空间架构与多页签分屏壳层

[← 上一卷：实证病灶审计与清退台账](01-codebase-xray-and-retirement-ledger.md) · [返回总契约](README.md) · [下一卷：云文档 Block AST 与亚克力工具栏 →](03-cloud-docs-block-ast-and-acrylic-toolbars.md)

为彻底消除 `web/` 与 `desktop-win/frontend/` 中残留的非亚克力企业后台拼贴感，直接将同盘姊妹仓 `project-dokidoki/frontend` 经过双引擎实测的 React 19 + `@base-ui/react` 设计系统、单向包分层与静态架构守卫**整建制迁入并适配办公空间原语**，在其上构建去后缀化的 Notion × 飞书云空间页面树与桌面级多页签分屏工作台。

## 一、`project-dokidoki/frontend` 整建制迁入与单向包拓扑

### 1. `web/` 内部 pnpm Workspace 单向依赖拓扑

```mermaid
flowchart BT
    Host["packages/host-ports\n宿主持久存储护栏 · 在线/离线门控 · 分包漂移静默续接 · 安全剪贴板 · 快捷键与安全区"]
    SDK["packages/contracts-sdk\nOpenAPI 3.1 编译期派生客户端 · Step-Up 原位单飞重放 · WS/SSE 实时频道池 · CAS 微批上传状态机"]
    I18N["packages/i18n\n五语种协商 · 日期/相对时间/字节本地化格式器 · 领域词包按需聚合"]
    DS["packages/design-system（整建制迁自 dokidoki + 办公扩展原语）\n首帧 boot-script 与 OKLab 预编译色板 · 五语种 :lang() CJK 字族 · 50+ 光学亚克力与器物物理原语"]
    Shell["packages/app-shell\n无框亚克力导轨 · 无限层级去后缀页面树 · 弹性多页签栏 · 左右无级分屏器 · Side Peek 宿主"]
    Domains["packages/domains/*\ncloud-docs · forms-studio · bitable · sheets · whiteboard · mindnotes · drive · office-preview · calendar-tasks · inbox · templates · settings"]
    App["apps/workspace（根路由与按需分包组装）\n并行预取 · 多实例内存句柄生命周期调度 · PWA 合规离线只读策略"]

    SDK --> Host
    DS --> I18N
    Shell --> DS
    Shell --> SDK
    Domains --> Shell
    App --> Domains
```

### 2. 从 `project-dokidoki/frontend` 直接迁入并全站接管的原语资产清单

| 资产层 | 迁入源码模块（源自 `project-dokidoki/frontend/packages/design-system`） | 在 Kanri `web/` 与 `desktop-win/frontend/` 的全量接管落点 |
|---|---|---|
| **首帧光学防线与色板令牌** | `tokens/boot-script.ts`、`tokens/palette.ts`、`styles/{theme,base-tokens-and-core,interactions-and-reduced-motion}.css` | 注入 `index.html` `<head>` 最前端：90%+ 净白 `#ffffff` / 净曜黑 `#141416` 零色雾画布、7 套高明度鲜活角色主色（默认清透樱花粉 `#f06e8e` 与清亮海天蓝 `#4581e1` 等一键秒切）、`OKLab` 悬停混白提亮与按下沉稳收色、渐变主题色呼吸光标、五语种 `:lang(zh-Hans \| zh-Hant \| ja \| ko \| en)` 正统字族与 `'Dkf Sans Fallback'` 度量校准、双轨 `prefers-reduced-motion`（保活旋转器与柔和呼吸进度条）。 |
| **动作与触底收影原语** | `actions/{Button,CopyButton,Fab,HoldButton,SoftIconButton,ToggleButton}.tsx`、`motion/ripple.ts` | 全站所有提交/新建/分享/工具栏按钮 100% 切换至此：细指针悬停抬升彩色空气柔影，按下 `95ms` 下沉至 `0.972` 并即刻 `box-shadow: none`（触底收影），异步在途态保持 100% 清晰文案并在底缘滑行 `3.5px` 双波流光（`aria-busy="true"` 与显式 `disabled` 粉彩底色严格区分）；高危快速清理动作（如清空回收站、重置表单答卷）采用 `HoldButton` 按住蓄力防误触。 |
| **无框双层光学亚克力浮层** | `overlays/{AcrylicSurface,AlertDialog,AlertModal,Dialog,Drawer,EmojiKaomojiPicker,HoverCard,Menu,ModalShell,Popover,Tooltip}.tsx` | 全部下拉菜单、右键菜单（`0ms` 瞬发含级联子菜单）、划词气泡岛、斜杠命令面板、字段拾取器继承一级镜面亚克力（`blur(20px) saturate(180%)` + 顶部镜面微高光 + 银灰空气浮影，零 `1px` 生硬外框）；全部确认与阻断提示窗统一采用**无框双层托盘 `AlertModal`**（上半温润信纸阅读区 + 下半高通透磨砂底托 + 阅读视线阶梯编舞 `0ms 图标 → 70ms 标题 → 140ms 正文与底栏`，受阻钟摆摇晃，脏草稿点 `×` 双路径安全退出，退场首帧 `pointer-events: none`）；桌面宽屏 `Dialog` 标题栏支持直接按住跟手拖拽；评论、文档表态与消息全面启用 `EmojiKaomojiPicker` 表情与颜文字面板。 |
| **内凹滑槽与跟手拖拽选择** | `navigation/{Segmented,PillSwitcher,TabBar,Breadcrumb,Pagination,SortControl,ScrollArea,Accordion}.tsx`、`selection/{Switch,Checkbox,RadioGroup,Select,Combobox,Autocomplete,Slider,CapsuleSlider}.tsx` | 编辑/修订/阅读三态切换、表单设计/投放/统计三栏切换、列表/看板/日历视图切换全面采用支持 `setPointerCapture` `1:1` 跟手拖拽磁吸落位的 `Segmented`（守住仅激活滑块起拖、`offsetLeft/offsetWidth` 布局测量与主键位掩码防幽灵拖拽四条物理底线）与非对称弹性拉伸 `TabBar`；所有开关与单复选框具备内凹滑槽微影与 `8px` 柔和呼吸光晕圈。 |
| **空间连续编排与封面氛围** | `choreography/{AsyncStage,MorphSwap,FluidCollection,CollapsibleRegion,RollingNumber,SharedStageElement}.tsx`、`display/{CoverAtmosphereScope,AnimatedIcon,AnimatedStateIcon,MediaImage,Lightbox,ImageCropper,ThumbCard,Avatar,Badge,Tag,Kbd,ShadingIcon,ColorPicker,ThemeSchemeCard}.tsx` | 彻底消除居中裸 `Loader2` 闪烁：所有页面、目录、表单与多维表首次加载走 `AsyncStage`（`120ms` 快请求静默 + 第 0 帧同格净灰同相骨架接棒，SWR 刷新保活在屏数据）；列表/卡片重排走 `FluidCollection`（`<ViewTransition>`）；云文档与表单头图挂载 `CoverAtmosphereScope` 提取封面 `OKLCH` 双钳制局部柔光（绝不污染根级 `--dkf-bg`）；版本号、答卷数、点赞表态数、上传完成数与同步速率全面接入 `RollingNumber` + `tabular-nums`；导航与工具栏采用偶数像素盒多构件 `AnimatedIcon`；工作台概览与模板中心点睛融入 `ShadingIcon` 轻巧步进装饰与微排版精神气。 |
| **表单与反馈基础组件** | `forms/{DateTimePicker,Field,FileDropzone,InputShell,NumberField,OtpInput,RichCommentBox,TagInput,Textarea,TextField}.tsx`、`feedback/{EmptyState,ErrorBoundary,InlineAlert,Progress,Skeleton,StageBootVeil,StatusStage,Toast}.tsx` | 接管全站输入槽（`border: 0` 无色相极浅净灰内凹槽 + 底部中心展开 `2px` 主题色/珊瑚红焦点线 + 3D 校验摇头）、五类语义 `EmptyState`（初次空白/筛选无果一键清空/需登录/无权限原位申请/已失效）与两级 `ErrorBoundary`。 |

### 3. `desktop-win/frontend/` 同步托盘亚克力家族统一

- `desktop-win/frontend/` 同样基于 React 19 + Vite，共享引入上述 `design-system` 轻量核心包（`boot-script`、`AcrylicSurface`、`Button`、`Switch`、`Segmented`、`Progress`、`RollingNumber`、`Badge`、`EmptyState`、`AlertModal`）；
- 托盘浮窗全面换装净白/曜黑清透亚克力表面、等宽翻牌传输速率、柔和双波同步进度条、冲突双栏对比托盘以及云原生套件 `.kanri.url` 文件的一键浏览器唤起反馈，使桌面托盘与 `web/` 办公空间呈现浑然一体的器物家族质感。

## 二、纯云空间优先信息架构（彻底隐去扩展名与网盘心智）

### 1. 「云空间（Workspace）」与「云盘附件区（Drive）」职责清晰解耦

| 维度 | 云空间主舞台（个人空间 + 团队/部门知识空间 `/s/:spaceId`） | 独立云盘附件区（`/drive` 及空间「原始文件库」视图） |
|---|---|---|
| **主角对象** | **页面（云文档）**、**表单**、**多维表格**、**电子表格**、**无限白板**、**思维笔记**及页面分组 | 原始二进制办公文档（`.pdf/.docx/.xlsx/.pptx`）、音视频、设计稿、`.zip` 归档、源代码与工程配置文件（`.json/.yaml/.toml/.env/.kanriignore`） |
| **命名与视觉展示** | **100% 隐藏底层技术后缀**，仅展示「自定义 Emoji/矢量图标 + 自然语言标题 + 在线协作者头像/评论互动计数」；无冰冷的字节大小或 SHA-256 哈希列 | 展示精准格式徽章、文件扩展名、等宽体积、版本号、签出锁状态与缩略图网格；完整保留文件夹拖拽批量上传与 `.kanriignore` 四层忽略预检工作台 |
| **层级组织心智** | **无限层级嵌套页面树（Notion / 飞书 Wiki 式）**：任意云文档、多维表、表单、电子表格、白板、思维笔记自身即可挂载子页面，无需先建死板的空文件夹 | 经典文件夹目录层级，与 `desktop-win/` 本地磁盘文件夹结构 `1:1` 直观对应（云空间内的六大云原生节点在本地同步盘中自动投射为只读 `.kanri.url` 安全云指针） |
| **新建体验** | 树节点右侧悬停点 `+` 或顶栏点 `+ 新建` → 选择套件类型（默认单击直创云文档）→ **`0ms` 无弹窗直接进入无标题画布并将呼吸光标聚焦在主标题上** | 支持拖拽本地文件/文件夹高速秒传、新建文件夹、新建代码/结构化配置文件（保留「可视化表单 ↔ CodeMirror 6 源码」注释无损双模编辑） |
| **双向连接桥梁** | 云文档 `/` 菜单或拖拽可直接将云盘文件作为高质感预览卡/灯箱附件嵌入正文 | 云盘中打开 `.docx` / `.xlsx` / `.csv` 只读高保真预览时，顶栏一键**「转为云空间在线文档 / 电子表格 / 多维表格」**开启多人实时协同 |

## 三、飞书桌面级多任务并行工作台壳层

```mermaid
flowchart TB
    subgraph WorkspaceChrome["app-shell 光学亚克力工作台壳层"]
        TopTabs["WorkspaceTabStrip（dokidoki 弹性胶囊多页签工作条）\n固定常驻页签(Pin) · 跟手拖拽重排 · 中键秒关 · 离线/同步微状态 · 新开页签 (+)"]
        subgraph MainStage["自适应双实例并行主画布"]
            LeftPane["PrimaryPane（主活跃舞台）\n如：正在编写的产品需求云文档"]
            Splitter["无级拖拽分屏手柄（双击 50:50 归中 / 键盘左右调节 / 一键互换主副屏）"]
            RightPane["SplitPane（右侧并排分屏舞台，按需开启）\n如：同步对照编辑的项目多维表 / 专业表单 / 思维笔记"]
        end
        Peek["AcrylicSidePeek（右侧宽版镜面亚克力快览浮层，按需滑出）\n收件箱消息原位批复 · 多维表记录详情页 · 双链快览（支持一键「钉入右分屏」或「放大为主页签」）"]
    end
    TopTabs --> MainStage
    MainStage -. "关联唤起" .-> Peek
```

### 1. 内嵌多页签工作条（`WorkspaceTabStrip`）交互细节

- **物理手感与视觉层次**：位于主工作区顶缘的一级亚克力细轨，激活页签滑块搭载 `dokidoki` 前导端先行探出、尾端弹性追赶的非对称胶囊动画；页签展示对象自定义图标、无后缀标题与未同步本地草稿呼吸圆点；
- **完整桌面级手势与快捷键**：
  - 单击侧边页面树在当前非固定活跃页签平滑接替；**`Ctrl/Cmd + 点击`、鼠标中键点击或右键「在新页签打开」**直接在右侧滑入新工作页签；
  - 支持将高频首页/任务表设为**固定常驻页签（Pinned Tab，紧凑图标化驻留左侧防误关）**；支持按住页签水平 `1:1` 跟手拖拽重排、鼠标中键秒关、「关闭其他 / 关闭右侧」上下文菜单及 `Alt + 1..9` / `Ctrl + PageUp/PageDown` 键盘秒切；
  - **工作现场持久化**：打开的页签序列、固定态、左右分屏配对关系及各页签阅读滚动锚点按账号与空间持久化于 `host-ports` 受管存储，刷新浏览器或次日重开瞬间还原完整办公桌面。

### 2. 同屏左右并排分屏（`SplitView`）与亚克力快览（`AcrylicSidePeek`）

- **左右并排对照办公**：通过 `Alt + 点击` 任意页面树节点/双链/表格记录、页签右键「移至右侧分屏」或顶栏分屏按钮，主舞台平滑展开左右双栏（最小安全内联宽度保护 + `@container` 容器查询自适应收拢两侧工具栏密度）；支持左看云文档需求、右填专业表单或拖拽卡片进多维表/白板；
- **三级渐进打开梯度**：在收件箱（`/inbox`）、任务中心（`/tasks`）、全文搜索或文档双链上点击关联条目时，支持「右侧亚克力 `Side Peek` 快览（不打断当前视线）」→ 顶栏一键**「固定为右侧并排分屏」**→ 或**「在独立工作页签全屏打开」**。

### 3. 多页签与双分屏下的确定性内存与句柄预算

同时打开十余个包含 Tiptap、Univer、Excalidraw、`@silurus/ooxml` WASM 或 PDF Worker 的页签时，若全部保活 DOM 与底层实例会迅速耗尽客户端内存：

- **活跃挂载上限（Active Engine Cap = 3）**：任意时刻仅**当前可见主屏（PrimaryPane）**、**当前可见右分屏（SplitPane，若开启）**与**展开态快览窗（Side Peek，若开启）**挂载真实编辑器/WASM 画布与活跃 Yjs WebSocket 房间；
- **后台页签热休眠与 `<120ms` 瞬时唤醒**：切入后台的隐藏页签立即将滚动比例、光标选区路径写入轻量内存会话表并确定性执行重型实例 `destroy()` 与 WS 退订（保留 TanStack Query 结构化数据热缓存与 IndexedDB 写前日志）；切回该页签时直接从内存热缓存 `0` 网络等待原位还原画布与光标位置，兼顾十页签并行顺手度与 1C1G/轻薄本低内存占用。
