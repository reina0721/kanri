# Kanri Web 用户端功能清单（已实现）

Web 用户端（`frontend/apps/web`）面向普通员工与团队资料协作，基于 Vite 8（Rolldown/Oxc）、TanStack Router、独立 Hono / `http-proxy-3` BFF、React 19、TypeScript、Zustand、TanStack Query/Virtual、`motion` v12、`vaul`、`minisearch`、CodeMirror 6、Yjs、`@base-ui/react` + 光学亚克力设计系统（`@kanri/design-system` / `@kanri/host-ports` / `@kanri/contracts-sdk` / `@kanri/app-shell` 多页签与左右并排分屏壳层 / `@kanri/domains/{cloud-docs,forms-studio,mindnotes}`）、`@silurus/ooxml` 单核高保真 Office 预览、`@univerjs/presets`（五语种 + 暗色联动 + 命令级增量 `univerOps` 协同）、`@excalidraw/excalidraw`（五语种 + 暗色联动 + 元素级 `boardElements` 协同）构建。界面全程采用面向云空间的去后缀自然语言，内置 5 种语言包（`en`、`zh-Hans`、`zh-Hant`、`ja`、`ko`）领域分包与 `tests/arch` 静态架构守卫，所有站点品牌与动态配置均通过 `GET /api/v1/site/config` 从后端管理控制台动态下发。

---

## 核心资料浏览、在线阅读与目录操作

- [x] **登录、自助注册、企业 SSO、Passkeys 与个人工作台**
  - 登录页（`LoginForm`）动态读取站点品牌、标语与登录方式配置，支持账号密码、首次登录/重置后强制改密内联表单（捕获 `403 accounts.password_change_required` 并提交 `/api/v1/auth/password-change-required`）、企业 OIDC/SAML 单点登录按钮、LDAP 企业目录登录、WebAuthn / Passkey 无密码登录（`@simplewebauthn/browser`）、强制 SSO 策略引导、TOTP 与邮箱双因素验证（2FA）、免密邮箱登录链接（`/auth/magic-link`），并按站点动态配置呈现自助注册（`/register`）与找回密码（`/forgot-password`）入口。
  - 敏感操作二次验证弹窗（`StepUpDialog`）与账号安全页（`SettingsPage`）支持 Passkey 生物识别/安全密钥登记、管理、删除与 Passkey Step-Up 验证。
  - 根路径（`/`）渲染个人工作台（`WorkbenchHomeView`），基于 `GET /api/v1/bootstrap`、`GET /api/v1/me/permissions` 与 `GET /api/v1/spaces/create-policy` 实时感知当前生效建库策略（`canCreateSpace`、可归属管辖部门清单 `managedTeams`——平台管理员返回全量组织部门——以及 `allowCrossDepartmentSpaces`/`defaultPublicAccessPreset`）：普通成员无建库权限时自动隐藏新建空间入口并展示联系管理员提示；超管、部门所有者与具备 `spaces.create` 权限者在工作区新建空间弹窗（`SpaceSwitcher`）中可正交选择「部门专属 / 跨部门共治（多选）/ 独立空间」、本部门初始成员预设（`ownerTeamMemberPreset`）与初始全员开放范围（`publicAccessPreset`），并在下拉列表中展示归属部门、共治与全员开放徽标；修复左侧栏 `空间权限` 盾牌图标与底部快捷栏裁切，并在目录树加载失败时提供重试提示；`UserMenu` 按实际后台权限动态呈现控制台入口；前端错误映射完整覆盖 `spaces.create_forbidden`、`spaces.owner_team_forbidden`、`spaces.user_quota_exceeded`、`auth.account_deleted`、`accounts.account_{banned,locked,deactivating,memorialized}` 与 `accounts.password_{change_required,unchanged}`，且客户端 HTTP 层在会话中途遇到 `401` 或账号删除/封禁响应时自动清空本地会话与缓存；展示当前员工可访问的资料空间（含作为归属/共治部门所有者隐式可见的部门空间，无权空间不展示）、“我的收藏”、“最近打开/编辑”、“我的分享 / 共享给我”、“标签汇总”快捷入口、空间容量摘要与全空间最近动态流（`/recent`、`/shares`、`/tags`）。
- [x] **目录树、排序筛选、拖拽整理与缩略图网格**
  - 顶部面包屑导航（`BreadcrumbsBar`，支持拖拽节点直接移入上级路径）、左侧可折叠与可拖拽调宽目录树（`TreePanel`，根节点与子文件夹均支持“加载更多”分页与签出锁徽标）、右侧网格/列表双视图切换（`FolderView`）。
  - 支持列头排序（名称/大小/版本/更新时间，网格视图同步提供排序器）、目录内实时筛选、列表行与网格卡片拖拽移动（含防成环校验）、网格视图懒加载 `GET .../thumbnail` 图片/文档缩略图与失败回退，以及全站可点击 `#tag` 标签筛选跳转。
  - 隐式穿越目录（`traverseOnly: true`）平滑引导进入子目录，仅显示当前员工有权访问的下级节点；空间/目录/文件工具栏严格依据 `effectiveCapabilities` 显隐下载、编辑、上传、删除、分享与权限入口。
- [x] **在线预览器、阅读器进阶、打印导出与防下载保护层**
  - 对接 `POST .../preview-session`、`GET /api/v1/storage/preview/{token}` 与服务端文档转换接口（`/preview/status`、`/preview/pages/{page}`），支持：
    - Markdown 排版渲染（目录大纲、GFM 表格、数学公式、代码高亮、Mermaid 图表、GitHub 五类 Callout 提示块与 `kanri-node://` 稳定内嵌附件）：`MarkdownPreview` 模块级稳定元素渲染器与独立 TOC 滚动高亮组件隔离重渲染，内嵌附件接入 TanStack Query 按动态 `streamGrantTtlSeconds` 缓存并发出 `purpose=embed`（不刷新、不刷高浏览计数、出错自动单次续票），`isKanriApiUrl` 仅对同源/后端流附加 `crossOrigin="use-credentials"` 保障外部图床正常展示，脚注锚点归一化且保存后经本地版本跟踪消除双拉闪屏。
    - 大体积源代码/日志/JSON/YAML/CSV 接入 `@tanstack/react-virtual` 虚拟滚动防卡顿；超动态阈值（默认 500 行）CSV 显示明确截断提示并提供列搜索与点击排序。
    - 基于 `pdfjs-dist` 的 PDF 与转换后 Office 文档阅读器：支持文本层选择复制（防下载模式自动禁用）、页内全文搜索与跳转、目录大纲书签侧栏、单页/连续滚动切换、`/preview/pages/{page}` 懒加载 LRU 缓存与下一页预取；Office 转换轮询接入 `AbortSignal` 与动态超时上限及重试入口。
    - 基于 `react-zoom-pan-pinch` 的图片灯箱支持同目录/同文档画廊左右切换、键盘方向键导航、原图分辨率/体积元信息及 HTTP/权限/字体失败原因诊断与下载兜底；音视频播放器支持令牌过期前自动续期、出错保进度续期及编码/网络失败诊断卡片；基于 `fflate` 在工作区、分享落地页与历史版本弹窗统一提供受体积上限保护的 ZIP 压缩包目录树在线浏览与内部轻量文件预览；对 `.heic`/`.psd`/`.raw` 等非浏览器原生图像与超 4 MiB 纯文本提供清晰引导与下载入口。
    - 在具备下载权限时提供文档打印与一键导出（PDF、纯 Markdown、独立 HTML）；防下载安全模式（`WatermarkShield` + `WatermarkProtectionContext`）按动态参数平铺服务端水印，拦截右键另存、`Ctrl+S/P/C` 及打印导出。
- [x] **Markdown 与多语言代码编辑器、全链路拖拽/粘贴上传、斜杠命令与冲突合并**
  - 支持原地切换在线编辑（`DocumentView`、`MarkdownEditor`、`MarkdownCodeEditor`），工具栏覆盖标题、列表（无序/有序/任务清单）、引用块、分割线、公式块、Mermaid 图表模板、Callout 提示块、表格、代码块与真实 `kanri-node://` 附件上传，并支持 `/` 斜杠命令面板与 `[[...]]` 双链自动补全。
  - 基于统一 `fileDropPaste.ts` 引擎修复并重构编辑器拖拽上传与剪贴板粘贴上传：区分外部文件与文本拖拽、`onDragOver` 正确放行并呈现半透明放置遮罩（`window.blur`/`dragend` 自动复位）、通用剪贴板截图自动语义化命名（`screenshot-YYYYMMDD-HHMMSS.ext`）、`p-limit` 并发上传（含富文本粘贴内嵌 Data URI 图片并发转存）、上传前校验父目录/空间 `create` 权限、纯代码模式（`mode="code"`）自动阻断 Markdown 注入、支持按后台 `site.portal.editorAttachmentSubfolder` 懒创建附件子目录，并通过 CodeMirror 6 `StateField` + `Decoration.widget` + `ChangeDesc.mapPos` 渲染行内进度与取消胶囊（零 Yjs CRDT 写入与零 Undo 历史污染）。
  - CodeMirror 6 扩展支持 TS/JS、Go、Python、SQL、HTML、CSS、XML、Rust、Java、Shell、Dockerfile、TOML、JSON、YAML、Markdown 语法高亮，开启行号槽、当前行高亮、括号匹配与代码折叠，并遵循个人默认编辑器布局偏好。
  - 保存时携带 `baseVersionNo` 与可选修改说明；遇到 `409 Conflict` 时自动打开左右对比合并弹窗（`ConflictMergeModal`）。
- [x] **拖拽上传、剪贴板粘贴上传、文件夹上传与断点续传**
  - 目录视图（`FolderView`）支持多文件与本地整个文件夹拖拽（`webkitGetAsEntry()`）、全局 `Ctrl+V` 粘贴截图/文件直传当前目录（自动跳过输入框与弹窗聚焦）及目录选择器上传（`uploadManager` + `UploadQueuePanel`），自动递归创建缺失目录层级并在 `window.blur`/`dragend` 复位拖拽遮罩；模板管理弹窗（`ManageTemplatesDialog`）支持拖入 `.md`/`.txt` 自动填充及粘贴/拖入图片自动上传嵌入；外部知识库导入向导（`ImportWizardDialog`）支持 `.zip` 拖拽上传；个人设置页（`SettingsPage`）支持头像区域拖拽或粘贴图片直接更换头像。
  - 前端使用池化 `hash-wasm` 流式计算文件摘要、按 `<=400` 分批调用 `POST /api/v1/storage/blobs/check` 实现去重秒传，并以 25 文件流式微批调度海量小文件上传（支持单文件与「全部取消」`AbortController` 立即中止哈希与传输、瞬态网络错误指数退避自动重试、小文件 `ArrayBuffer` 规避连接重置及 UTF-8 255 字节文件名校验）；虚拟滚动上传队列面板（`UploadQueuePanel`、`@tanstack/react-virtual`）支持暂停、恢复、重试、全部取消与断点续传，并完整解析后端 JSON、S3 XML 及 HTTP 413/504/507 策略拒收错误。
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
- [x] **文件与文件夹受控分享与二维码**
  - 分享管理弹窗（`ShareModal`）支持对单个文件或整个文件夹生成链接，配置浏览/下载权限、访问范围、提取码（带显隐切换）、有效期与最大浏览次数，支持 `qrcode.react` 生成二维码与 SVG 下载，并在启用 `site.portal.allowTokenRevealAfterCreate` 时支持在有效分享列表与「我的分享」中安全复现复制；全站剪贴板操作统一经 `copy-to-clipboard` 兼容明文 HTTP 与 HTTPS 环境。
  - 独立分享落地页（`ShareLandingPage`）先通过 `GET /api/v1/shares/{token}` 探测状态，展示真实链接有效期（与短时 `streamExpiresAt` 区分）及剩余访问次数、提取码显隐切换、超百条文件夹“加载更多”分页、全套预览器与服务端水印、明文 HTTP 访客 Cookie 兼容与第三方 Cookie 拦截诊断引导。
- [x] **空间设置、归属共治治理、容量明细与空间级 Webhook（`/s/:spaceId/settings`）**
  - 为具备 `manage_acl` 权限的空间管理员提供 4 标签空间治理页：基础属性、归属与跨部门共治管理（展示创建人状态、全员开放状态、无主/预警健康态并支持编辑主归属/共治部门及 `syncDepartmentAcl` 同步策略）、水印/默认密级标签配置及归档/取消归档（`SpaceSwitcher` 支持查看已归档空间）；逻辑/回收站/历史/物理去重容量明细；空间级 Webhook 增删改、通配事件勾选、密钥轮换、连通性测试与投递重投；自定义属性模式编辑。
- [x] **细粒度权限设置抽屉与诊断器**
  - 右侧滑出式权限抽屉（`AclDrawer`）支持空间、目录与单文件级权限治理，空间级视图顶部展示归属/跨部门共治与治理健康横幅；集成员工模糊搜索选择器（`EmployeePicker`，对接 `GET /api/v1/users/directory`）、部门/项目组选择（支持配置部门内职级范围 `any`/`manager_and_above`/`owner_only` 与「包含子部门」开关）、RBAC 角色选择（`role`，具备角色可读权限时自动呈现）及全体登录员工授权（`all_users`），并展示后端水合主体名与 RBAC 角色规则。
  - 默认提供 8 套内置与自定义权限预设卡片（默认推荐纯 Allow「仅在线查看（推荐）」`viewer`，并在对全体员工或部门叠加显式拒绝规则如 `online_viewer` 时实时弹出高风险冲突警告条），支持高级展开自由配置 12 项原子能力（允许/显式拒绝）、编辑已有规则、设置过期时间与节点级安全策略（二次验证、审批与允许下载 IP CIDR），五语种术语与控制台完全对齐。
  - 独立权限开关（`inheritParent`）由 Radix `Switch` 与 `AlertDialog` 确认守卫保护；“权限诊断”页签可选择任意员工查看其生效权限、缺失权限、受组织安全天花板（Org SCP）裁剪的能力清单及本地化命中的上级/直属/拒绝规则来源（`GET .../acl/effective`）。

## 搜索定位、个人设置与实时更新

- [x] **全局搜索与命令面板（`Ctrl+K`）**
  - 顶部快捷入口与 `Ctrl+K` 唤起基于 `cmdk` 的全局命令面板（`CommandPalette`），接入 TanStack Query 请求去重与取消、正文命中高亮片段（纯 React 安全渲染 `SearchSnippet`，自动解码 HTML 实体并净化原始 `kanri-node://` URI）、相对路径展示、文件类型（Markdown/PDF/图片）与时间范围多维筛选；工作区顶栏路由监听自动将 `/s/:spaceId/*` 同步至侧栏空间切换器。
  - 侧边栏搜索面板（`SearchPanel`）同步提供实时防抖搜索、类型与时间多维筛选、高亮片段展示及翻页浏览。
- [x] **前端工程底座、编辑可靠性与窄屏/打印体验升级**
  - 接入全量后端 OpenAPI 3.1 → TypeScript 契约类型生成（`pnpm run api:generate` / `api:check`）、TanStack Query（`QueryClientProvider`）、路由与重型查看器/编辑器（`MarkdownEditor`、`PdfCanvasViewer`）`React.lazy` 代码分割与动态五语种按需加载，清理未使用依赖。
  - 实现基于 IndexedDB（含 `localStorage` 回退）的本地草稿自动保存与恢复横幅；修复树索引 `flatPages` 双链自动补全、标题快捷切换重复叠加 `#`、单片续传会话 ID、超百条目录分页查找、登出清空上传队列、未登录主题切换误发远端 PATCH、`<1280px` 移动端 TOC 下拉入口、可下载水印文档打印恢复（`data-print-protected`）以及分享文本预览跨源凭据（`credentials: 'include'`）。
- [x] **个人中心、通知偏好、Web Push 与账号自助能力**
  - 个人设置页（`SettingsPage`）支持头像上传与实时预览、账号注册时间本地化展示（`profile.createdAt`）、昵称/个人邮箱修改（双验证码校验）、所属组织/部门/项目组列表查看（完整区分 `organization` / `department` / `group`）、5 语种切换、三态主题、时区、强调色、减少动效与默认编辑器布局偏好实时生效，以及按动态 `security.login` 策略三模式修改密码（直接改密 / TOTP 或邮箱 2FA / 邮箱验证码，配备共享实时 `<PasswordPolicyChecklist>` 校验清单）。
  - 账号安全页支持验证器/邮箱两步验证登记与关闭、个人 DLP 与当前 IP 状态查看、活跃会话受信任设备标记与单条/全设备一键登出（可选保留当前会话）。 登记组件
  - 个人访问令牌（`kr_pat_`）按界面语言展示作用域说明并受后台白名单与有效期上限约束；同步设备页支持桌面/移动同步终端解绑、展示已挂载空间名称与同步修订号、在管理员配置 `desktopDownloadUrl` 时呈现「下载 Windows 安装包」一键按钮，并支持移动端离线加密缓存租约管理（受 `mobileOfflineCacheEnabled` 控制）；通知偏好页（受 `notificationsEnabled` 控制）支持站内/邮件/推送开关、静音类型、免打扰时段、汇总频率与浏览器 Web Push（`/sw-push.js`）订阅、测试推送及设备管理。
- [x] **文档评论、版本批注、CAS 附件与 `@提及`（`features/comments`）**
  - 受 `commentsEnabled` 动态控制；右侧评论抽屉支持按文档或指定历史版本发表批注、正文划词选区锚定、嵌套回复串、行内编辑/删除（Radix `AlertDialog`）、解决/重开状态筛选、`@` 联动员工目录自动补全（含中文/日文/韩文 IME `isComposing` 保护）及 `?commentId=` 通知深链高亮定位。
  - 评论主输入框与回复框均集成统一 `AttachmentDropComposer`，支持拖拽文件或 `Ctrl+V` 粘贴截图作为 CAS 附件（遵循后台 `portal.comments*` 策略），评论卡片通过 `SecureAttachmentGallery` 展示缩略图（点击打开全局 `ImagePreviewDialog` 灯箱）与权限感知下载按钮。
- [x] **意见与反馈抽屉及通知深链（`features/feedback`）**
  - 受 `GET /api/v1/site/config` 中 `features.feedbackEnabled` 动态启停，在顶栏、用户菜单（`UserMenu`）与命令面板（`CommandPalette`）提供统一入口；支持「提交反馈」与「我的反馈」双标签页。
  - 提交表单遵循后台热配分类、长度与附件上限，内置拖拽/粘贴截图上传（`AttachmentDropComposer`）与透明可取消勾选的脱敏页面/浏览器诊断信息卡片；「我的反馈」支持按状态筛选、查看时间轴详情、附件灯箱预览/下载与双向补充回复，站内通知中心（`NotificationsDrawer`）支持点击 `feedback.*` 通知直达对应反馈详情。
- [x] **文档签出锁与 Yjs 实时多人协同编辑（`features/collab`）**
  - 在目录树、文件列表与文档顶栏展示排他锁/提醒锁状态、持锁人与到期倒计时，支持签出、续期、释放与管理员强制解锁（受 `locksEnabled` 控制）。
  - 基于 `yjs` + `y-codemirror.next` + `y-protocols` 对接 `/collab/session`、`/collab/ws` 与 `/collab/archive`，支持多人实时协同编辑、在线协作者头像与选区光标感知、指数退避自动换票重连状态与一键归档正式版本（受 `collabEnabled` 控制）。
- [x] **站内通知中心与实时更新推送（`features/notifications`, `RealtimeClient`）**
  - 顶栏通知铃铛与未读计数徽标（受 `notificationsEnabled` 控制）展开通知抽屉，集中展示提及、评论回复、审批结果、锁变更与权限变动并支持单条/全部已读及点击跳转。
  - `RealtimeClient` 支持 WebSocket 优先与 SSE 自动降级及指数退避重连，在空间过滤前优先路由用户级通知事件（`notification.created`/`notification.read`）并向锁/评论/审批状态树分发实时变更事件，受 `site.portal.realtimeEnabled` 与 `realtimeAutoRefresh` 控制。
- [x] **批量节点操作与流式 ZIP 打包下载**
  - 目录视图（`FolderView`）支持列表/网格多选复选框、全选与底部浮动批量工具栏（`z-40` 避让上传队列），提供批量移动、批量复制、批量标签编辑（`BatchTagsDialog`）、按 `<=200` 自动分片执行的批量删除（含清空当前页自动回填下一页）与流式 ZIP 打包下载（含 Step-Up 二次验证支持与跳过无权文件提示），并在文件预览页、文档页与目录顶栏提供直观的一键删除入口。
  - 回收站（`TrashPage`）支持多选分片批量还原、批量彻底清除及带确认的一键「清空回收站」；文件夹分享落地页（`ShareLandingPage`）支持在具备下载权限时一键打包下载整个分享目录为 ZIP。
- [x] **多级审批提交与审核工作台（`features/approvals`）**
  - 在启用 `approvalRequired` 的目录编辑保存时自动捕获 `spaces.approval_required` 并弹出审批提交向导（`SubmitApprovalModal`），支持配置单级或多级串行审批链（审核人、会签人数、SLA 小时数）。
  - 顶栏与侧边栏内置审批抽屉入口（含待审批计数徽标，`ApprovalsDrawer`），支持“待我审批 / 我提交的 / 空间审批”筛选；审批详情弹窗（`ApprovalDetailModal`）展示多级进度步进条、超时升级状态、行级红绿 Diff 对比以及批准、驳回、撤回与委派转交操作。
- [x] **双向链接、反向链接面板、文档模板、空间蓝图与结构化元数据**
  - 编辑器内部链接补全对接 `GET /api/v1/links/suggest` 支持跨目录与跨空间补全，阅读器支持点击未创建的 `[[页面]]` 链接快捷建档，文档详情右侧/移动端展示反向链接面板（`BacklinksPanel`）与失效出链提示。
  - 目录工具栏支持“从模板新建文档”（`NewFromTemplateModal`，实时预览 `{{title}}`/`{{date}}`/`{{author}}`/`{{space}}` 变量替换）与空间模板管理（`ManageTemplatesDialog`）；新建空间弹窗（`SpaceSwitcher`）支持选择组织空间蓝图一键初始化目录与种子文档。
  - 文档头部挂载结构化属性条（`DocumentMetadataBar`），支持行内编辑生命周期状态、负责人、生效日期、复审周期、“标记已复审”及按空间属性模式驱动的自定义字段；工作台与侧边栏提供“待复审文档”卡片（`ReviewsDueWidget`）；侧边栏搜索面板支持按文件类型、体积区间、生命周期、负责人、复审截止日、标签与自定义属性分面筛选并保存检索预设。
- [x] **合规保护态标识（`features/retention`）**
  - 在空间切换器、目录页、文档页与回收站实时读取空间合规状态，展示 Legal Hold 与 WORM 只读保护徽标，并对受保护节点的删除与清空按钮提供禁用态与原因提示。

## Office 全家桶只读在线浏览、协作与伴随格式（纯只读、零在线编辑）

- [x] **电子表格交互式只读阅读器（`SpreadsheetPreviewViewer`，`.xlsx`/`.xlsm`/`.xltx`/`.xls`/`.ods`/`.et`）**
  - 对接后端分页结构化电子表格预览接口，基于 `@tanstack/react-virtual` 实现大表虚拟滚动只读浏览：支持底部多工作表标签切换、冻结首行、列宽还原、隐藏工作表脱敏提示、选中单元格只读内容与公式栏（遵循后台脱敏策略）、表内实时搜索与按列筛选、分页加载更多，并支持在「表格视图」与「PDF 视图」间一键切换（遵循 `defaultSpreadsheetView`，异常时提供 PDF/下载平滑降级）；`PdfCanvasViewer` 采用 Vite `?worker&url` 同源打包 `.js` Worker（配合 Nginx `.mjs` MIME 与 `/static/` `=404` 边界）彻底消除动态导入失败。
  - 全程挂载 `WatermarkShield` 保护层，`preview_only` 模式禁用复制并隐藏复制操作，零原始二进制下载泄露。
- [x] **演示文稿只读放映阅读器（`PresentationSlideViewer`，`.pptx`/`.pptm`/`.ppsx`/`.potx`/`.ppt`/`.odp`/`.dps`）**
  - 提供独立只读放映界面：左侧幻灯片胶片栏 + 自适应 16:9 / 4:3 主舞台 + 键盘翻页（`←`/`→`/`Space`/`Home`/`End`/`G`/`N`/`F`）+ `IntersectionObserver` 懒加载缩略图总览网格 + 可折叠演讲者备注面板（对接 `/preview/slides/meta`）+ 全屏演示模式（全屏根节点内部持续保留 `WatermarkShield` 水印与防下载保护），支持 Range 整本共享文档与缩放/网络请求解耦（缩放 0 重复拉取），并支持「幻灯片视图 / PDF 视图」切换（遵循 `defaultPresentationView`）。
- [x] **Word / 富文本只读阅读器增强与统一协调器（`OfficeDocumentViewer`、`DocxNativeViewer`、`PdfCanvasViewer`、`WatermarkShield`）**
  - 在服务端 PDF / 高密栅格图片页流视图中，允许下载的常规预览默认以 HTTP `206` Range（`GET .../preview/document`，`disableAutoFetch: true`、`rangeChunkSize: 65536`）流式加载线性化 PDF，配合命令式 `MutationObserver` 自愈 `<WatermarkShield>` 水印层；高密与防下载场景继续自动切换逐页烧录/光栅页流；支持后端 `DocumentMeta` 书签大纲侧栏、转换引擎来源徽标（`Gotenberg` / `LibreOffice` / `Built-in`）、高密栅格保护徽标、手动重绘与受控「导出为 PDF」（含 Step-Up 2FA 重试）；对 `password_protected`、`file_too_large`、`corrupted_archive`、`format_disabled`、`timeout`、`converter_unavailable` 与 `rasterizer_unavailable` 展示本地化诊断卡片。
  - 当控制台 `officeClientViewerMode` 放行且非 `preview_only`/强制水印/高密栅格模式时，通过独立原始流令牌 `rawStreamUrl` 绕过服务端 PDF 转换，按需代码分割懒加载 `docx-preview`（Apache-2.0）与 `rtf.js`（MIT）提供保留页边距、表格、图片与自动标题大纲的浏览器原生只读排版视图，并解析结构化错误响应；默认策略（`download_allowed_only`）下严格拒绝在受保护场景加载原始 Office 二进制。
- [x] **Office 文件协作壳、文档属性与搜索命中定位（`FilePreviewView`、`CommandPalette`、`SearchPanel`）**
  - 为非纯文本与 Office 预览页补齐文档/版本评论抽屉入口（`CommentsDrawer`、实时未解决评论徽标与 `?commentId=` 通知深链）、签出锁状态栏（`LockBadgeBar`，支撑本地编辑签出锁定与同步回传防覆盖流程）及文档属性弹窗（标题、作者、主题、页/表/幻灯片数、转换引擎、MIME、大小、版本与 SHA-256）。
  - 全局命令面板（`CommandPalette`）与侧栏搜索面板（`SearchPanel`）点击文件命中结果时自动携带 `?q=` 查询词，在 PDF 与电子表格预览器中自动填充检索并定位匹配项。
- [x] **Office 历史版本预览、语义对比、分享异步化与 Markdown 内嵌卡片**
  - `VersionPreviewModal` 完整支持 Office 历史版本只读预览（对接 `?versionNo=` 渲染、表格/幻灯片视图与水印继承）以及邮件/EPUB 历史版本预览；`HistoryDrawer` 对 Office/PDF/邮件/EPUB 任意两版本展示服务端抽取的红绿语义文本 Diff 与说明提示。
  - `ShareLandingPage` 接入专属分享 Office 异步预览、按页懒加载、电子表格只读标签视图、幻灯片放映视图及邮件/EPUB 预览，严格传递 `viewToken`/`password` 并执行 `preview_only` 与 `WatermarkShield` 保护。
  - `MarkdownNodeAttachment` 对嵌入正文的 `kanri-node://` Office 节点渲染带格式图标、体积、缩略图与一键只读预览弹窗的文档卡片（工作区与分享落地页均保留 `WatermarkShield`）。
- [x] **伴随办公格式只读阅读器（`EmailArchiveViewer` `.eml`/`.msg` 与 `EpubBookViewer` `.epub`）**
  - 受站点 `enabledFormats` / `disabledFormats` 动态策略控制并独立懒加载：使用 `postal-mime`（MIT-0）与 `@kenjiuno/msgreader`（Apache-2.0）解析邮件头、正文与附件清单，经 `rehype-parse` + `rehype-sanitize` 纯 HAST→React 渲染防 XSS（零 `dangerouslySetInnerHTML`），默认按 `emailBlockRemoteImages` 拦截外链追踪图片并提供手动放行入口；使用 `epubjs`（BSD-2-Clause）提供 `.epub` 章节目录、翻页与字号调节并挂载 `WatermarkShield`。

## 移动响应式、无障碍、PWA 离线阅读、外部导入与 AI 知识助手

- [x] **移动端、平板适配与无障碍（a11y）全面达标**
  - 为 `<1280px` 视口提供浮动目录大纲（TOC）按钮与滑出式抽屉；文档编辑器使用 `100dvh` 避免移动端地址栏裁切；触屏设备与键盘焦点（`focus-within`）可直接点按目录树节点操作菜单。
  - 在工作区与分享落地页新增「跳至主内容」（Skip-to-main）入口与 `<main id="main-content">` 地标；文件列表与分享目录行补齐 `Enter`/`Space` 键盘激活与 `focus-visible` 焦点环；`TooltipWrapper` 为图标按钮自动补齐本地化 `aria-label`，表单控件补齐 `htmlFor`/`id` 语义关联。
- [x] **PWA 安装与策略合规离线只读缓存**
  - 基于 `vite-plugin-pwa`（`injectManifest` 模式）与统一 `src/sw.ts` 生成 `manifest.webmanifest` 与 Service Worker（融合静态资源预缓存、`/api/` 强制 `NetworkOnly` 与浏览器 Web Push 事件），并提供安装提示横幅（`PwaInstallPrompt`）。
  - 实现基于 IndexedDB 的离线只读缓存（`offlineCache.ts`），严格执行 `canCacheDocumentForOffline` 策略护栏：拒绝缓存带水印、仅预览（`preview_only`）或禁止下载的文档，离线状态自动降级只读展示缓存副本，登出时自动清空本地缓存，并在个人设置页提供缓存管理与一键清理。
- [x] **外部知识库导入向导（`ImportWizardDialog`）**
  - 对接后端异步外部知识库导入接口（`/api/v1/spaces/{spaceId}/imports*`），在空间目录页提供 Markdown / Obsidian / Yuque ZIP、Confluence Space Export 与 Notion Export 上传向导，采用去重上传实时轮询解析进度，展示成功节点数、重写链接数与结构化告警明细。
- [x] **可选 AI 知识助手与编辑器内辅助（`AiAssistantDrawer`、`DocumentView`）**
  - 按 `GET /api/v1/site/config` 中 `ai.enabled` 动态启停；提供右侧滑出式 AI 知识助手抽屉，支持针对当前空间或全库发起问答与混合语义检索，展示附带来源节点与版本链接的引用卡片。
  - 在文档视图与编辑器顶栏集成 AI 辅助菜单，一键触发文档摘要生成与自动标签建议。
- [x] **现代化 Wiki 视觉表达与 TipTap v3 三模式编辑器**：
  - 升级无边框对齐阅读画布，支持 YAML Frontmatter 解析（文档封面、图标、副标题/摘要、宽窄版面切换与 CJK+Latin 字数/预计阅读时间统计），补齐 `--table-header-bg`、标题锚点定位与 `prefers-reduced-motion` 支持。
  - 升级代码块头部语言栏、换行切换与内联复制按钮；Mermaid 图表卡片支持居中自然尺寸、图表/源码切换、SVG 下载与全屏缩放灯箱；升级语义 Callout（`tip`/`note`/`warning`/`caution`）图标与自定义标题，并开启单美元行内 KaTeX 数学公式。
  - 引入 `@tiptap/react` v3 所见即所得块级编辑器（含浮动格式菜单、表格操控、拖拽/粘贴上传与 Frontmatter 无损保留），支持 `WYSIWYG | Split | Markdown` 三模式切换与偏好持久化，并恢复草稿保留、本地自动保存、`?q=` 搜索定位、出链解析与 IME 快捷键保护。
- [x] **Wiki 全格式内容舞台统一表达与多媒体/二进制阅读器增强（`WikiStageShell`, `FileTypeIcon`, `StructuredTextPreview`, `MediaStudioPlayer`, `BinaryFilePassport`）**：
  - 构建 16 类统一文件分类（`fileTaxonomy.ts`）与按类别持久化记忆的三档自适应舞台宽度（阅读 `860px` / 宽版 `1240px` / 全宽 `100%`），在文档视图（`DocumentView`）、文件预览视图（`FilePreviewView`）、目录树（`TreePanel`）与目录网格/列表（`FolderView`）统一呈现可折叠上下文条、右侧通用大纲/文件检视器（含一键复制完整 SHA-256）与反向链接导航及上下同级翻页卡片（`WikiSiblingFooter`）。
  - 为 Go/TS/JS/Python/Rust/SQL/CSS/HTML/JSON/YAML/TOML/INI/CSV/Diff/`.kanriignore` 抽取结构化大纲并支持行/列联动跳转（`extractStructuredOutline.ts`），升级 JSON 交互树（`StructuredDataTree`）、基于 `rehype-sanitize` 的安全 HTML/SVG 沙箱预览（`SafeMarkupPreview`）、音视频演播卡片（`MediaStudioPlayer`）及高质感二进制档案卡（`BinaryFilePassport`），并同步增强 PDF、Office、图片、ZIP（自动选中 `README.md`）、EPUB 与邮件阅读器的大纲联动与阅读视口高度。
- [x] **类 `.gitignore` 多层级文件夹上传忽略规则、预检工作台与规则学习中心（`ignoreRules.ts`, `UploadPreflightDialog`, `IgnoreRulesEditor`, `UploadRulesSettingsTab`）**：
  - 实现线性时间零 ReDoS `.gitignore` 语义匹配引擎，支持否定放行（`!`）、仅匹配目录（`/`）、根锚定、`/**/` 等全部通配模式，内置 5 套预设规则（敏感密钥、系统垃圾、版本控制与构建产物、IDE 元数据、媒体临时文件）与 4 层叠加栈（内置预设 → 个人全局 → 空间个人/共享规则 → 目录内 `.kanriignore`/`.gitignore`，`.kanriignore` 优先），并在拖拽扫描阶段执行早期目录剪枝（`extractDroppedEntriesWithPrune`）。
  - 文件夹上传前唤起虚拟滚动预检工作台（`UploadPreflightDialog`）：展示剪枝目录、密钥泄漏风险告警、逐文件命中层级溯源徽标、空间强制规则锁保护及快捷反向加规（单次/存入空间/存入个人全局）；提供内嵌 6 卡片 `.gitignore` 交互速查手册与实时路径测试器（`IgnoreRulesEditor`），并在个人设置「上传规则」与空间设置支持规则同步至空间根 `.kanriignore`。
- [x] **飞书级视觉体系、1C1G 全视口单核预览、云文档 2.0、多维表格与任务协作全栈升级**：
  - 默认主色调切换为飞书青蓝（`#3370ff`）与纯白画布、`#f5f6f7` 冷静侧栏（保留翡翠绿等多主题切换），新增 Zero-FOUC 首屏脚本、CJK 五语种字体栈与双轨减动效；侧边抽屉升级为非遮罩停靠面板（`DockedSidePanel`），修复 `Ctrl+K` IME/ProseMirror 快捷键冲突，升级四类 Office/PDF 客户端单核全视口阅读器。
  - 新增飞书式 60px 全局左侧导轨（`GlobalAppRail`）、统一消息与待办中心（`/inbox` `ActionableInboxView`，内联权限审批/文档审批/@提及）、个人云盘（`/drive` `MyDriveView`）、跨空间快捷方式与一键发布团队空间弹窗、空间概览置顶门户（`SpaceOverviewPortal`）、折叠式 `+ 新建` 下拉与 `<article>` 拉伸链接卡片、Wiki 文档嵌套子页树与右侧迷你刻度大纲条。
  - 交付自助权限申请闭环（`AccessRequestGateView` 实时自动解锁、`RequestAccessInlinePopover`、`UnifiedShareAndAccessModal` 与治理告警一键修复）。
  - 升级云文档 2.0：支持在 WYSIWYG 模式下直接实时 Yjs 协同编辑、新增 7 类飞书 `/` 富媒体块、思维导图双视图（`MindNotesView`）、纯前端 `.docx` ↔ 云文档无损互转（`docxConverter.ts`）以及 Office 预览页一键转为云文档/多维表格 CTA。
  - 交付 `Kanri Base` 多维表格全视图（Grid/Kanban/Form/Dashboard + 公开收集表单 `/form/:token` + `/bases` 目录）、1C1G 纯前端公式在线表格（`OnlineSpreadsheetView`）、文档底部表情表态（`DocumentReactionsBar`）、修订建议面板（`TrackChangesSuggestionsPanel`）、任务中心（`/tasks` `TasksCenterView` + 文档复选框同步）、员工资料悬浮卡（`EmployeeProfileCard`）与 7 套内置模板中心（`/templates` `TemplateCenterView`）。
- [x] **云文档 TipTap v3 块级架构、多套件工作台与前端工程守卫**：
  - 升级云文档 TipTap v3 块级架构：为文档节点分配稳定 `blockId`，新增左侧块槽 `+`/`⋮⋮` 拖拽与动作手柄、支持 Markdown 无损往返的 2/3/4 多列分栏布局、完整保留删除痕迹的修订建议模式（Suggesting）及行内接受/拒绝浮层（Accept/Reject Popover）、行内子页面清单区块（Child Sub-pages）、实时 Kanri 套件嵌入块（Kanri Suite Embeds）与多处联动同步块（Synced Blocks）。
  - 升级多套件工作区编排与个性化体验：新增通用浮层侧栏预览（`SidePeekHost`）、活跃引擎上限为 3 的多页签保活宿主（`EngineKeepAliveHost`，`Active Engine Cap = 3`）、支持真实套件并行渲染的分屏副窗格（`SplitSecondaryPane`）、零弹窗即时建档（`?focusTitle=1`）、支持动态增删排序的个人工作台首页模块自定义（`WorkbenchHomeView`）、自定义 OKLab 强调色拾色器（Custom OKLab Accent Picker）及多套件实时在线协作感知（multi-suite live presence）。
  - 固化首屏与框架基线：统一 `theme-storage.ts`、`index.html`（经 `vite.config.ts` 注入）与 `stores/ui.ts` 的 Zero-FOUC 本地存储键并兼容旧键迁移，配置 TanStack Router 根级兜底与错误边界，在 `globals.css` 集成 `@tailwindcss/typography` 与 `tw-animate-css`，并在 `frontend/tests/arch/workspace-functional-invariants.test.ts` 锁定上述回归守卫与 `@kanri/design-system` `style` 导出条件。
- [x] **Vite 8 + TanStack Router + Hono BFF 架构、Carbon GDSF-Landlord 引擎调度、虚拟化导航与云文档三模式排版**：
  - Web 运行时架构演进至 Vite 8（Rolldown/Oxc）+ TanStack Router（`autoCodeSplitting`、`defaultPreload: 'intent'`）+ 独立 Hono / `@hono/node-server` / `http-proxy-3` BFF（`vite build && node scripts/build-server.mjs` 输出 `.output/server/index.mjs`），提供 `/_web/healthz` 探针、`/api/runtime-env`、HTTP/SSE/WS 透明代理与 `/share/:token`、`/form/:token` 服务端 OG `<meta>` 注入。
  - 建立统一 TanStack Query 键与查询注册表（`spaceQueries` / `nodeQueries`），支持目录树到节点详情的 O(1) 缓存预种，配合 `65ms` 悬停与 `0ms` `pointerdown` 意图预加载消除切页等待。
  - 引入 Carbon GDSF-Landlord 成本加权引擎驱逐策略（`180 MB` 内存预算、`α=0.5`、老化时钟）与 React 19 `<Activity>` 多页签保活，在控制重型编辑/预览引擎内存上限的同时保留页签即时切换状态。
  - 扁平化重构虚拟滚动目录树（`TreePanel`，基于 `@tanstack/react-virtual`、缓存 `Intl.Collator` 与共享事件委托菜单），并实现 `<1ms` 五语种本地 `minisearch` + 服务端混合 `⌘K` 检索。
  - 接入 60fps `motion` v12（`<LazyMotion>` + 异步 `domMax`、`layoutId` 弹簧切换胶囊）、`vaul` 移动端手势抽屉、`react-top-loading-bar` 顶部加载进度条与零重渲染 `SidePeekHost` 拖拽调宽。
  - 深化云文档三模式编辑与阅读体验：提供纸质级阅读排版、100% 不透明 `/` 斜杠与选区浮动菜单、Quick Block Starter Bar，以及零下划线、清晰 YAML Frontmatter 呈现的 CodeMirror 6 亮/暗双色 IDE 级 Markdown 主题。
- [x] **媒体沉浸式灯箱、实时协同全链路容错与飞书 × Notion 单层 `48px` 顶栏**：
  - 引入 `yet-another-react-lightbox`（含 `Zoom`、`Thumbnails`、`Fullscreen`、`Counter`、`Download` 与 `WatermarkShield` DLP 水印保护），在文件夹视图与云文档内嵌图点击时就地弹出沉浸式灯箱并支持同目录 `←/→` 切换与一键进入详情页；单页 `ImageZoomViewer` 修复 `react-zoom-pan-pinch` 滚轮步长并禁用裸滚轮误放大（仅 `Ctrl/Cmd + 滚轮`、双指捏合与按钮缩放），底部悬浮胶囊 HUD 替代冗余顶部条，文件名与下载入口全页仅出现 1 次。
  - 修复后端 `collab/engine` 在默认 `mem-cache` 拓扑下漏检 `cache.IsActive(cs)` 导致的票据核销 `401` 无限重连根因；前端严格按 `canEdit && !lockedByOther` 门控 `实时协同` 开关（只读用户彻底隐藏），为 `<TipTapCanvas>` 增加 `sessionId` 隔离与 `UniqueID` provider 事件适配消除切入协同瞬间崩溃，并在 `KanriYjsProvider` 落地 6 态断路器与 AWS Decorrelated Jitter 退避。
  - 后端 `site.portal` 新增热生效 `workspaceTabStripMode`（`'hidden' | 'compact'`，默认 `'hidden'`），同步 Console 控制台配置与个人 `/me/settings` 开关，并将 `tabsStore` 按 `accountId` 隔离、引入 50 步有界导航历史栈与后台 GDSF-Landlord + `<Activity>` 保活解耦；`NodeCollaborationShell` 借助 `NodeShellHeaderSlotContext` 将原 6 层堆叠工具栏（`253px–313px`）收敛为单层 `48px` 上下文顶栏（`< >` 前进/后退、单行面包屑、条件锁/只读徽标、子舞台投射与 `⋯ 更多` 治理菜单），二级元数据在二进制/媒体预览默认收进信息面板。
- [x] **全站版本并发控制、单飞幂等保存队列与六大套件三路语义合并架构**：
  - 后端 `spaces` 精准拆分 `spaces.version_conflict` / `spaces.name_conflict` / `spaces.sync_conflict`（彻底消灭模糊 409 文案），丰富 `ConflictError`（含 `expectedVersionNo`、`currentVersionNo`、`currentUpdatedBy`、`currentUpdatedAt`、`sameActor` 与 `<=256 KiB` 内联 `currentContent`），在 `UpdateFileContent` 落地 `Idempotency-Key`（`otter/v2` + `singleflight` 15 分钟回执缓存）与同内容 SHA-256 短路，并在 `publishSpaceUpdated` 广播 `versionNo`/`blobHash`；`bitable` 落地 `baseCells` 字段级三路自动合并与视图增量更新；`forms` 落地可选 `baseSchemaVersion` CAS 守卫；`site.portal` 新增 4 项热生效编辑器并发与防抖策略（`editorConflictPolicy`、`editorAutoSaveDebounceMs`、`editorAutoSaveMaxWaitMs`、`editorMaxTransientSaveRetries`）。
  - 前端引入零依赖 MIT 开源库 `node-diff3` + `microdiff`，构建按 `${spaceId}:${nodeId}` 全局单飞的 `SaveCoordinator`（`p-limit(1)` + Capacity-1 合并邮箱 + 规范 `['node']`/`['tree']` 缓存原子回写 + 聚焦快捷键 `usePaneSaveShortcut`），在云文档、Univer 在线表格、Excalidraw 白板、MindNotes 脑图、Bitable 多维表与 Forms 表单全量落地确定性三路自动合并、退出协同同步刷盘握手、历史还原静默快进、移除幽灵协同房间并彻底消灭 409 后的静默覆盖与无限弹窗风暴。
- [x] **表单双轨预览、一键发布安全闭环与云文档零变更 `[+]` / `/` 块编辑重构**：
  - 表单全链路升级：后端新增 `GET /api/v1/forms/public/{shareToken}?preview=1` 鉴权草稿预览与 `POST .../attachments` 访客附件真实上传，严格在 `GET` 阶段防未发布草稿泄漏并校验 `org_scoped_teams_roles` ACL、时间窗与 `publicRateLimitPerMinute` 限流，前端排除 `*.invalid_password` 401 误清当前会话；落地共享 `<FormRespondentStage>`（`react-hook-form` + `zod` 实时校验）支撑设计器内即时干跑预览与 `/form/:token?preview=1` 预览横幅，将 `FormsStudioView` 接入单层 `48px` 顶栏实现一键发布/暂停/恢复与 `@dnd-kit/sortable` 题目拖拽排序，修复下拉框透底与星级评分统计图。
  - 云文档编辑重构：引入官方 `@tiptap/suggestion` 并复用 `@floating-ui/react`、`cmdk`、`@tiptap/extensions`（`TrailingNode`）与 `@tiptap/extension-drag-handle-react`；彻底替换点击 `[+]` 直接写入 `/`+`\n` 的旧逻辑为零变更锚定 `Popover` 块菜单（`Esc` 0 残留、空行原地替换），支持 `/` 与中文全角 `／`、修复 `/3cols` `cols` 属性与 100% 五语种对齐、修复 Placeholder 复合 CSS 选择器、对齐标题/阅读/编辑左轴（Zero-CLS）并将 `[+]`/`[⋮⋮]` 精准定位在正文左侧外边距，补齐标题 `Enter` 落焦正文与阅读态顶栏精简。
