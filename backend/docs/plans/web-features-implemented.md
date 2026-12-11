# Kanri Web 用户端功能清单（已实现）

Web 用户端（`web/`）面向普通员工与团队资料协作，基于 React 19、TypeScript、Vite、Zustand、CodeMirror 6、Radix UI、`pdfjs-dist`、`react-zoom-pan-pinch`、`cmdk`、`hash-wasm`、`papaparse`、`diff`、`p-limit` 与 `lowlight` 构建。界面全程采用面向文档与目录的自然语言，内置 5 种语言包（`en`、`zh-Hans`、`zh-Hant`、`ja`、`ko`）源码静态用键、词库键集与插值占位符自动校验，所有站点品牌、上传分片、搜索防抖、分享策略、水印样式与实时推送开关均通过 `GET /api/v1/site/config` 从后端管理控制台动态下发。

---

## 核心资料浏览、在线阅读与目录操作

- [x] **登录与个人工作台**
  - 登录页（`LoginForm`）动态读取站点品牌、标语与登录方式配置，支持账号密码登录、TOTP 与邮箱双因素验证（2FA），以及受登录策略与邮件就绪状态共同控制的免密邮箱登录链接（`/auth/magic-link`、`MagicLinkVerifyPage`）。
  - 根路径（`/`）渲染个人工作台（`WorkbenchHomeView`），展示当前员工可访问的资料空间（无权空间不展示）、“我的收藏”快捷入口（含所属空间名称）、空间容量摘要与全空间最近动态流（`GET /api/v1/spaces`、`GET /api/v1/me/bookmarks`、`GET /api/v1/me/activity`）。
- [x] **目录树与文件列表空间**
  - 顶部面包屑导航（`BreadcrumbsBar`）、左侧可折叠与可拖拽调宽目录树（`TreePanel`，支持分页展开）、右侧网格/列表双视图切换（`FolderView`，对接 `/tree` 与 `/breadcrumbs`）。
  - 隐式穿越目录（`traverseOnly: true`）平滑引导进入子目录，仅显示当前员工有权访问的下级节点；空间/目录/文件工具栏严格依据 `effectiveCapabilities` 显隐下载、编辑、上传、删除、分享与权限入口。
- [x] **在线预览器与防下载保护层**
  - 对接 `POST .../preview-session`、`GET /api/v1/storage/preview/{token}` 与服务端文档转换接口（`/preview/status`、`/preview/pages/{page}`），支持：
    - Markdown 排版渲染（目录大纲、GFM 表格、数学公式、代码高亮、Mermaid 图表与 `kanri-node://` 稳定内嵌附件）。
    - 纯文本、源代码、JSON、YAML 与 CSV/TSV（`papaparse` 表格/源码切换 + `lowlight` 语法高亮，无 `dangerouslySetInnerHTML`）。
    - 基于 `pdfjs-dist` 的 Canvas 分页 PDF 与转换后 Office 文档阅读器（缩放、旋转、适宽、跳页）、基于 `react-zoom-pan-pinch` 的图片/SVG 灯箱，以及音视频流式播放。
  - 防下载安全模式（`WatermarkShield` + `WatermarkProtectionContext`）：当 `canDownload: false` 或空间开启水印时，按 `preview.renderer` 动态配置的透明度、旋转角度与字号平铺服务端水印文本（`watermarkText`），隐藏下载与复制/外链入口，拦截右键另存、`Ctrl+S/P/C` 及打印输出（`@media print`），并内置 DLP 二次验证弹窗（`StepUpDialogHost`）与锁/审批/配额/IP 受限提示。
- [x] **在线编辑与冲突合并**
  - Markdown 与代码/配置文件（JSON、YAML 等）支持原地切换在线编辑（`DocumentView`、`MarkdownEditor`、`MarkdownCodeEditor`），支持工具栏真实附件上传（`kanri-node://`）、`Ctrl+S` 快捷键、未保存变更离开保护（Radix `AlertDialog` + `beforeunload`）与内联标签管理。
  - 保存时携带 `baseVersionNo` 与可选修改说明；遇到 `409 Conflict` 时自动拉取最新服务端内容并打开左右对比合并弹窗（`ConflictMergeModal`，基于 `diff`），支持可视化合并保存、另存为新文件（含 Windows 文件名校验）或放弃本地修改。
- [x] **拖拽上传、文件夹上传与断点续传**
  - 支持多文件与本地整个文件夹拖拽（`webkitGetAsEntry()`）及目录选择器上传（`uploadManager` + `UploadQueuePanel`），自动递归创建缺失目录层级。
  - 前端使用 `hash-wasm` 流式计算文件摘要并批量调用 `POST /api/v1/storage/blobs/check` 实现去重秒传；大文件依据 `site.portal` 动态配置的分片阈值、分片大小与并发数通过 `p-limit` 分片上传，并对接 `GET /api/v1/storage/uploads/{uploadId}` 与 `POST .../parts/{partNumber}/ack` 支持暂停、恢复、重试与断点续传。
  - 遇到同名文件冲突时，有覆盖权限者可选择覆盖或重命名，仅可上传（`contributor_append`）用户收到明确提示并直接重命名上传。
- [x] **目录整理与跨平台文件名校验**
  - 支持新建文件夹、在线新建文档、重命名、基于目录选择弹窗（`FolderPickerDialog`）或拖拽移动（含防成环检测与根目录放置区）及复制文件（`POST /folders`、`PATCH /nodes/{id}`、`POST /nodes/{id}/copy`）。
  - 所有新建、重命名、另存与上传入口实时校验 Windows 跨平台文件名规范（拦截非法字符、尾随空格/点、以及 `CON .txt` 等保留名称）。

## 历史版本、动态流、回收站、分享与细粒度权限

- [x] **历史版本与对比恢复**
  - 右侧滑出式历史版本抽屉（`HistoryDrawer`）按时间轴展示修改人头像/姓名（通过员工目录解析）、修改来源（网页/桌面同步）、修改说明与时间，支持分页加载。
  - 支持勾选任意两个历史版本进行左右并排或单栏红绿文本对比（`DiffViewer`，对接 `GET .../versions/diff`）、弹窗只读预览任意历史版本内容（`VersionPreviewModal`），以及具备 `history_restore` 权限者的无损版本恢复（Radix `AlertDialog` 二次确认）。
- [x] **空间动态流与同步批次撤回**
  - 空间动态抽屉（`ActivityDrawer`）展示近期新增、修改、整理与桌面同步批次记录（`GET .../revisions`、`GET .../sync/batches`），解析操作人真实姓名与头像，具备权限的成员可在二次确认后撤回桌面同步批次。
- [x] **回收站与定向还原**
  - 删除节点时展示空间配置的回收站保留天数提示；回收站页面（`TrashPage`）展示删除人头像/姓名（`deletedBy`）、原路径与剩余保留天数。
  - 支持一键还原到原位置、通过 `FolderPickerDialog` 还原到指定目录，以及有权限者经 Radix `AlertDialog` 确认后的彻底清除（对接 `/trash*`）。
- [x] **文件与文件夹受控分享**
  - 分享管理弹窗（`ShareModal`）支持对单个文件或整个文件夹生成链接，配置“仅在线浏览（禁下载）”或“浏览与下载”（按节点 `download` 能力裁切）、仅内部员工或公开访问（受 `site.portal.allowPublicShares` 动态控制）、提取码、有效期（默认读取 `site.portal.defaultShareExpireDays`）与最大浏览次数，并可随时撤销。
  - 独立分享落地页（`ShareLandingPage`）先通过 `GET /api/v1/shares/{token}` 探测状态：内部链接未登录时引导登录回跳，加密链接无初始报错直接呈现提取码输入，文件分享支持全套预览器与服务端水印，文件夹分享支持浏览子目录树并在线预览或下载子文件（`POST /api/v1/shares/{token}/tree`、`POST /api/v1/shares/{token}/nodes/{nodeId}/access`）。
- [x] **细粒度权限设置抽屉与诊断器**
  - 右侧滑出式权限抽屉（`AclDrawer`）支持空间、目录与单文件级权限治理，集成员工模糊搜索选择器（`EmployeePicker`，对接 `GET /api/v1/users/directory`）与部门/项目组选择。
  - 默认提供 7 套内置与自定义权限预设卡片（含能力说明），支持高级展开自由配置 12 项原子能力（允许/显式拒绝）、编辑已有规则、设置过期时间与节点级安全策略（二次验证、审批与允许下载 IP CIDR）。
  - 独立权限开关（`inheritParent`）由 Radix `Switch` 与 `AlertDialog` 确认守卫保护；“权限诊断”页签可选择任意员工查看其生效权限、缺失权限及本地化命中的上级/直属/拒绝规则来源（`GET .../acl/effective`）。

## 搜索定位、个人设置与实时更新

- [x] **全局搜索与命令面板（`Ctrl+K`）**
  - 顶部快捷入口与 `Ctrl+K` 唤起基于 `cmdk` 的全局命令面板（`CommandPalette`），接入 TanStack Query 请求去重与取消、正文命中高亮片段（纯 React 安全渲染 `SearchSnippet`）、相对路径展示、文件类型（Markdown/PDF/图片）与时间范围多维筛选。
  - 侧边栏搜索面板（`SearchPanel`）同步提供实时防抖搜索、类型与时间多维筛选、高亮片段展示及翻页浏览。
- [x] **前端工程底座、编辑可靠性与窄屏/打印体验升级**
  - 接入全量后端 OpenAPI 3.1 → TypeScript 契约类型生成（`pnpm run api:generate` / `api:check`）、TanStack Query（`QueryClientProvider`）、路由与重型查看器/编辑器（`MarkdownEditor`、`PdfCanvasViewer`）`React.lazy` 代码分割与动态五语种按需加载，清理未使用依赖。
  - 实现基于 IndexedDB（含 `localStorage` 回退）的本地草稿自动保存与恢复横幅；修复树索引 `flatPages` 双链自动补全、标题快捷切换重复叠加 `#`、单片续传会话 ID、超百条目录分页查找、登出清空上传队列、未登录主题切换误发远端 PATCH、`<1280px` 移动端 TOC 下拉入口、可下载水印文档打印恢复（`data-print-protected`）以及分享文本预览跨源凭据（`credentials: 'include'`）。
- [x] **个人中心、双因素认证、PAT 与桌面同步设备管理**
  - 个人设置页（`SettingsPage`）支持头像上传与实时预览（`POST /api/v1/me/avatar`）、昵称修改、5 语种实时切换与三态主题（跟随系统/浅色/深色）同步至 `/api/v1/me/settings`、按 `security.login` 动态密码策略提示修改密码。
  - 账号安全页支持验证器登记、恢复码、经密码和实收验证码确认的邮箱登记，以及密码与验证码双重确认的关闭操作。登录需要强制绑定时，员工可先登记验证器或可用的邮箱。 [登记组件](../../../web/src/features/auth/FactorEnrollment.tsx)
  - PAT 权限卡片及已签发令牌按界面语言显示范围标题与说明，切换语言时刷新服务端说明。默认到期时间由签发端根据后台策略计算。
  - 个人访问令牌（`kr_pat_`）页签按 `security.pats` 配置动态控制启用状态、作用域白名单与有效期上限；同步设备页签展示各设备平台/系统/架构/IP/待擦除标记，支持经 Radix `AlertDialog` 确认后远程解绑（`/api/v1/me/tokens`、`/api/v1/sync/clients`）。
- [x] **批量节点操作与流式 ZIP 打包下载**
  - 目录视图（`FolderView`）支持列表/网格多选复选框、全选与底部浮动批量工具栏，提供批量移动、批量复制、批量标签编辑（`BatchTagsDialog`）、批量删除与流式 ZIP 打包下载（含 Step-Up 二次验证支持与跳过无权文件提示）。
  - 回收站（`TrashPage`）支持多选批量还原与批量彻底清除；文件夹分享落地页（`ShareLandingPage`）支持在具备下载权限时一键打包下载整个分享目录为 ZIP。
- [x] **多级审批提交与审核工作台（`features/approvals`）**
  - 在启用 `approvalRequired` 的目录编辑保存时自动捕获 `spaces.approval_required` 并弹出审批提交向导（`SubmitApprovalModal`），支持配置单级或多级串行审批链（审核人、会签人数、SLA 小时数）。
  - 顶栏与侧边栏内置审批抽屉入口（含待审批计数徽标，`ApprovalsDrawer`），支持“待我审批 / 我提交的 / 空间审批”筛选；审批详情弹窗（`ApprovalDetailModal`）展示多级进度步进条、超时升级状态、行级红绿 Diff 对比以及批准、驳回、撤回与委派转交操作。
- [x] **双向链接、反向链接面板、文档模板、空间蓝图与结构化元数据**
  - 编辑器内部链接补全对接 `GET /api/v1/links/suggest` 支持跨目录与跨空间补全，阅读器支持点击未创建的 `[[页面]]` 链接快捷建档，文档详情右侧/移动端展示反向链接面板（`BacklinksPanel`）与失效出链提示。
  - 目录工具栏支持“从模板新建文档”（`NewFromTemplateModal`，实时预览 `{{title}}`/`{{date}}`/`{{author}}`/`{{space}}` 变量替换）与空间模板管理（`ManageTemplatesDialog`）；新建空间弹窗（`SpaceSwitcher`）支持选择组织空间蓝图一键初始化目录与种子文档。
  - 文档头部挂载结构化属性条（`DocumentMetadataBar`），支持行内编辑生命周期状态、负责人、生效日期、复审周期、“标记已复审”及按空间属性模式驱动的自定义字段；工作台与侧边栏提供“待复审文档”卡片（`ReviewsDueWidget`）；侧边栏搜索面板支持按文件类型、体积区间、生命周期、负责人、复审截止日、标签与自定义属性分面筛选并保存检索预设。
- [x] **合规保护态标识（`features/retention`）**
  - 在空间切换器、目录页、文档页与回收站实时读取空间合规状态，展示 Legal Hold 与 WORM 只读保护徽标，并对受保护节点的删除与清空按钮提供禁用态与原因提示。
- [x] **实时更新推送与轻提示**
  - 客户端实时连接器（`RealtimeClient`）通过 `POST /api/v1/realtime/tickets` 换取一次性票据，优先建立 WebSocket（`/api/v1/realtime/ws`）并在代理受限时自动降级至 SSE（`/api/v1/realtime/sse`），带指数退避重连与编辑态保护。
  - 受 `site.portal.realtimeEnabled` 与 `site.portal.realtimeAutoRefresh` 控制：支持顶部温和横幅提示（`RealtimeBanner`，“资料已更新，点击刷新” / “权限已变更”）或在非编辑状态下静默刷新目录与空间视图。
