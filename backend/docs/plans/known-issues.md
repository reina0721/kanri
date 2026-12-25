# Kanri 待修复问题与缺陷台账（Known Issues）

跨端统一缺陷与体验待修复清单，与需求路线图（`*-features-unimplemented.md`）解耦维护。每条记录以唯一编号（`ISS-xxx`）追踪影响端、严重级别、复现现象、根因定位与验收标准。

## 分级与记录约定

- **严重级别**：
  - `P0`：系统不可用、数据损坏或安全漏洞。
  - `P1`：核心功能不可用或前后端契约报错（功能阻断）。
  - `P2`：国际化（i18n）缺失、术语晦涩、界面展示异常等影响可用性的缺陷。
  - `P3`：交互引导、表单校验提示等细节体验优化。
- **状态流转**：`open`（待修复）→ `in_progress`（修复中）→ `fixed`（已修复并验证，合入时填写关联提交或日期）。
- **跨端归属**：使用标签 `web` / `console` / `backend` / `desktop-win` / `deploy` 标识所有需要联动的端，避免同一根因分散在多个文档中重复记录。

## 汇总索引

| 编号 | 级别 | 类型 | 影响端 | 状态 | 问题摘要 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| [ISS-001](#iss-001-web-端分享链接无法生成前后端枚举契约不一致) | `P1` | `bug` / `contract` | `web`, `backend` | `fixed` | Web 端分享链接选择「允许在线查看与下载」或「仅登录员工可访问」时均无法生成 |
| [ISS-002](#iss-002-console-精细权限治理中心未完全接入-i18n大量暴露技术命名) | `P2` | `i18n` / `ux` | `console`, `backend` | `fixed` | Console 精细权限中心大量控件、12 项原子权限与内置预设暴露英文/原始技术键 |
| [ISS-003](#iss-003-web-端个人访问令牌pat权限分配直接展示原始作用域字符串) | `P2` | `i18n` / `ux` | `web` | `fixed` | Web 端个人访问令牌（PAT）权限勾选仅展示原始 scope 字符串，未展示人类可读说明（实测暴露深层双根因，见 [ISS-010](#iss-010-web-端个人访问令牌权限文案未生效并展示语言代码)） |
| [ISS-004](#iss-004-console-首次初始化向导密码不足-8-位时校验提示不明确) | `P3` | `ux` / `validation` | `console` | `fixed` | Console 首次初始化向导超级管理员步骤密码不足 8 位时误报「请先完整填写必填项」 |
| [ISS-005](#iss-005-console-调用-requirebeareronly-高危运维审计接口存在鉴权断层) | `P1` | `auth` / `bug` | `console`, `backend` | `fixed` | 高危系统更新与审计接口强制 Bearer 鉴权，但默认 PAT 白名单不含 `admin:*` 导致 Console 无法签发有效令牌 |
| [ISS-006](#iss-006-console-系统更新控制面未开放后端已实现的自定义更新源与升级回滚能力) | `P1` | `feature-gap` / `ux` | `console` | `fixed` | Console 系统更新页仅展示 4 个只读字段，后端已实现的 7 个自定义源、校验、检查、预下载与升级回滚接口全部未接入 |
| [ISS-007](#iss-007-console-系统配置管理未完全开放基础设施初始化后只读运行时配置缺表单与回滚) | `P2` | `feature-gap` / `ux` | `console`, `backend` | `fixed` | 基础设施初始化后彻底只读无重配入口；运行时配置仅裸 JSON 且缺少修订历史/回滚、开关编辑与密钥状态页 |
| [ISS-008](#iss-008-console-后台-rbac-页面缺失角色权限绑定界面无法授权自定义运维角色) | `P2` | `feature-gap` / `rbac` | `console` | `fixed` | 后端与前端 API 已支持 `PUT /admin/rbac/roles/{id}/permissions`，但 RBAC 页面未提供角色勾选/绑定权限 UI |
| [ISS-009](#iss-009-web-端-muted-主题令牌语义冲突导致全局多处渲染浅黑色块) | `P2` | `ui` / `theme` | `web` | `fixed` | Web 端 `--muted` 被设为文字深灰色而组件按 shadcn 约定混用 `bg-muted` 与 `text-muted-foreground`，导致顶部 `Ctrl K`、搜索筛选悬停等组件出现同色浅黑色块 |
| [ISS-010](#iss-010-web-端个人访问令牌权限文案未生效并展示语言代码) | `P2` | `i18n` / `bug` | `web`, `backend` | `fixed` | PAT 权限卡片仍显示原始 `profile:read` 且说明显示字面量 `zh-Hans`（`i18next` 冒号命名空间截断 + 后端 `Catalog.Render` 返回值顺序写反） |
| [ISS-011](#iss-011-邮箱两步验证跳过发信校验与确认直接开启且无法关闭) | `P0` | `security` / `bug` / `contract` | `web`, `backend`, `console` | `fixed` | 未配置邮件服务且无验证码确认流程即可一键开启邮箱 2FA，开启后因无邮件通道与关闭接口 `purpose` 契约漂移导致彻底无法关闭甚至锁死账号 |
| [ISS-012](#iss-012-web-与-console-存在缺失-i18n-键及残留硬编码文案) | `P2` | `i18n` / `ux` | `web`, `console` | `fixed` | Web 空间切换器直接裸露 `nav.workbench` 缺失键；日/韩语局部未译、Console 登录页存在硬编码 `2FA Code`，且缺少 i18n 漏键自动守卫 |
| [ISS-013](#iss-013-站点品牌与公开运行时配置契约失配导致前端未生效) | `P1` | `contract` / `bug` / `ux` | `web`, `console`, `backend` | `fixed` | Setup 与 `site.branding` 配置的产品名等站点信息在前端完全不生效：后端 `GET /api/v1/site/config` 与 Web `PublicSiteConfig` 存在大面积结构与字段名失配，Console 亦未消费站点品牌配置 |
| [ISS-014](#iss-014-公开地址错误污染同源预览下载流导致分享预览与图片加载失败) | `P1` | `architecture` / `bug` / `ux` | `backend`, `web`, `console`, `desktop-win` | `fixed` | `site.branding.publicBaseUrl` 被强行拼入同源预览/下载流 URL，导致本地/内网调试下分享页 `.md` 预览误报格式不支持、已上传图片裂图且全屏灯箱空白 |
| [ISS-015](#iss-015-markdown-编辑器附件协议被清洗剥离且非图片附件交互与渲染缺失) | `P1` | `bug` / `ux` | `web`, `backend`, `console` | `fixed` | Markdown 预览管线清洗吞掉 `kanri-node://` 导致插入图片全部裂图；非图片附件无链接解析与卡片渲染、PDF 误走图片标签，且「附件」按钮定位与副作用不清晰 |
| [ISS-016](#iss-016-资料空间水印模板前后端占位符语法不一致导致字面量泄漏) | `P2` | `contract` / `bug` | `console`, `backend`, `web` | `fixed` | Console 默认生成双花括号 `{{user}} · {{date}}` 而后端仅替换单花括号 `{userName}` / `{date}`，导致文档与分享预览水印显示畸形字面量 `{{user}} · {2026-12-09}` |
| [ISS-017](#iss-017-非回环明文-http-部署下会话-cookie-被浏览器拒收导致无法登录且报错误导) | `P1` | `auth` / `deploy` / `ux` | `backend`, `console`, `web` | `fixed` | 非回环明文 HTTP 部署下，`kanri_session` 硬编码 `Secure: true` 导致浏览器静默丢弃 Cookie；登录成功后的 `/api/v1/me` 返回 401，Console 误报「Authentication is required」，Web 静默重定向死循环 |
| [ISS-018](#iss-018-yjs-实时协同日志无压缩截断票据仅存进程内存且绕过审批闸口) | `P0` | `security` / `bug` / `scale` | `backend` | `fixed` | Yjs 协同删除历史更新前不做 CRDT 状态压缩、协同票据存于进程内 map 破坏多节点、自动归档配置未接线、且协同归档直接绕过目录 `approvalRequired` 策略 |
| [ISS-019](#iss-019-文档审批未校验指定审批人且先发布正式版本后改状态存在并发竞态) | `P1` | `security` / `bug` | `backend` | `fixed` | `canApprove()` 忽略 `reviewerAccountIds` 仅按 `manage_acl` 放行；`Approve()` 先提交正式文件版本再更新审批状态，并发审批或中途崩溃可致重复发布 |
| [ISS-020](#iss-020-纯-go-文档预览剥离非-ascii-字符且-pdf-水印硬编码拉丁字体导致-cjk-失效) | `P1` | `bug` / `i18n` | `backend` | `fixed` | 无 Gotenberg 时纯 Go Office 预览通过 `sanitizeASCII` 将所有 CJK 字符替换为空格；`WatermarkPDF` 硬编码 Helvetica 导致中文员工姓名水印渲染异常，且预览缓存无淘汰机制 |
| [ISS-021](#iss-021-全文检索丢弃正文高亮片段存在-n1-回表风暴及嵌入式索引跨进程锁冲突) | `P1` | `bug` / `perf` | `backend`, `web` | `fixed` | `spaces.SearchNodes` 丢弃全文引擎返回的 `Snippet` 与 `Score`；搜索热路径逐条回表 `GetNodeDetail`（最多 500 次）、按字节截断 UTF-8，且默认嵌入式 Bleve 无法在多进程/多副本间共享 |
| [ISS-022](#iss-022-桌面同步清单每页全扫空间且子树筛选晚于分页导致越界返回) | `P1` | `bug` / `security` / `perf` | `backend` | `fixed` | `GetSyncManifest` 每次分页均加载全空间活跃节点与 ACL；`filterManifestSubtree` 在分页切片后执行，目标根目录不在当前页时会原样返回整页未过滤节点 |
| [ISS-023](#iss-023-console-员工详情页-pat团队与活跃会话存在三处实态-dto-契约漂移) | `P1` | `contract` / `bug` | `console` | `fixed` | Console 员工详情页手写 DTO 与后端实际字段失配：单条吊销 PAT 请求 `/tokens/undefined`、所属团队渲染空白 `()`、活跃会话 IP 与最后活跃时间恒为 `—` |
| [ISS-024](#iss-024-console-提权-bearer-过期触发整站登出非管理员无权兜底放行且缺失-acl-二次验证入口) | `P1` | `auth` / `security` / `ux` | `console` | `fixed` | 任意 React Query 401（含提权 Bearer 过期）均清空会话并跳回登录；空权限数组导致普通员工看到全量导航；开启 `requireStepUpOnAclChange` 后 `/acl` 缺少解锁入口导致管理员自锁 |
| [ISS-025](#iss-025-web-单片续传提交旧会话-id超百条目录上传冲突失灵且登出未清理上传队列) | `P1` | `bug` | `web` | `fixed` | 单片续传重建会话后仍用旧 `activeUploadId` 调用完成与中止接口；目录上传与覆盖查找硬编码仅查第 1 页 100 条；用户登出后未清空 `useUploadQueueStore` 导致上传跨账号残留 |
| [ISS-026](#iss-026-web-编辑器双链自动补全数据源恒为空且自动保存开关未接落盘逻辑) | `P2` | `bug` / `ux` | `web` | `fixed` | `internalLinkCompletion` 读取的 `flatPages` 始终为空数组导致 `[...]` 与 `[[...]]` 补全失效；工具栏自动保存勾选框未绑定任何持久化逻辑，刷新或崩溃直接丢稿 |
| [ISS-027](#iss-027-web-窄屏目录大纲消失可下载水印文档被打印样式隐藏且多处交互缺少无障碍语义) | `P2` | `ux` / `a11y` | `web` | `fixed` | `<1280px` 视口隐藏侧栏 TOC 且正文 TOC 硬编码关闭导致窄屏完全无大纲；`@media print` 隐藏所有带水印文档影响有下载权限者打印；文件列表行与大量图标按钮缺少键盘访问与本地化 `aria-label` |
| [ISS-028](#iss-028-console-多处列表与下拉硬编码百条截断错误静默呈空且高危操作缺确认) | `P2` | `ux` / `contract` | `console` | `fixed` | 员工/部门/空间/角色/特性开关等下拉与列表硬编码 `pageSize: 100` 且无分页；多页面吞掉 `isError` 伪装为空列表；特性急停、配置回滚、角色覆盖、ACL/PAT 删除与立即 GC 缺少二次确认 |
| [ISS-029](#iss-029-ci-缺少-pr-门禁与前端静态检查发布未产出签名更新源且容器指标仅回环监听) | `P2` | `ops` / `ci` | `backend`, `console`, `web`, `deploy` | `fixed` | GitHub Workflows 仅监听 `push` 到 `main`/标签，PR 无自动检查且未跑前端 Lint/Knip；发布流程未启用 `-audit` 与 `-publish-feed`；`/metrics` 硬限回环地址导致容器外 Prometheus 无法采集 |
| [ISS-030](#iss-030-对象存储缺少位置归属头像脱离拓扑声明且实时网关缓存路由过早求值失效) | `P1` | `architecture` / `bug` | `backend` | `fixed` | `storage_blobs` 未记录物理 `storeId`，热切对象存储即导致旧文件 404 与假去重；`profiles` 头像未声明 `KindBlob` 脱离拓扑与 GC；`realtime/gateway` 装配期提前求值缓存路由恒获 `nil` |
| [ISS-031](#iss-031-s3-对象存储强制浏览器跨域直传无同源中继导致-web-端无法上传任何文件) | `P0` | `architecture` / `bug` / `ux` | `backend`, `web`, `console` | `fixed` | 使用 S3 兼容对象存储（RustFS/MinIO/SeaweedFS/R2 等）时，新建在线文档正常，但 Web 端上传任何文件均触发跨域 CORS 预检拦截并报错 `Failed to fetch`；缺失同源流式中继通道、分片 `UploadPart` 代理、动态传输模式策略及 `publicBaseUrl` 接线 |
| [ISS-032](#iss-032-大文件上传超时与上游策略报错失真图片预览无中文字体及多后缀预览缺失) | `P0` | `architecture` / `bug` / `ux` | `backend`, `web`, `deploy` | `fixed` | 大文件上传完成因 30s 写超时、S3 `http.Client.Timeout` 强杀流、本地二次全量扫描复制及上游 4xx/5xx 笼统报错导致失败并提示失真；无 CJK 字体或幽灵秒传与 `application/octet-stream` MIME 污染导致图片及多后缀文件预览失败 |
| [ISS-033](#iss-033-wordoffice-预览返回-500-及每次访问实时重算导致服务器卡顿) | `P0` | `architecture` / `bug` / `perf` | `backend`, `web`, `console`, `deploy` | `fixed` | `DocxNativeViewer` 复用会触发服务端 PDF 转换的流链接、已归档 `go-pdf/fpdf` 在含非 BMP 字符或复杂图片时崩溃且恢复中间件未记录崩溃位置；每次翻页/缩放/搜索均实时拆页、烧水印、重解析整个表格与光栅化，导致高 CPU 与明显卡顿 |
| [ISS-034](#iss-034-sso-登录清空团队成员部门职级越权rbac-更新字段错位及组织删除遗留孤儿权限) | `P0` | `security` / `bug` / `ux` | `backend`, `console` | `fixed` | SSO/LDAP 每次登录误调全量覆盖清空同组其他成员；团队 `manager` 可自提为 `owner` 或移除 `owner`；`rbac.UpdateRole` `ds` 字段名错位导致元数据更新静默丢失且改名未同步镜像；删部门遗留孤儿 ACL/RBAC 规则；Console `/teams` 误标组织类型且裸露账号 UUID |
| [ISS-035](#iss-035-acl-全员授权契约错位422超管诊断失真权限提权自锁及三平面治理断层) | `P0` | `security` / `bug` / `contract` / `ux` | `backend`, `console`, `web` | `fixed` | Console 与 Web 选择「全员」授权时发送 `authenticated` 触发后端 422；ACL Explain 诊断其他超管恒判 `SuperAdmin=false`；`manage_acl` 缺不可超授、反自锁与上下级保护；Org SCP 天花板未拦截 ACL；规则列表裸露 UUID 且缺角色主语、团队职级/子部门开关与动态配置 |
| [ISS-036](#iss-036-空间列表裸露创建人-uuid子部门职级继承失真rbac-计数失实显式拒绝陷阱及后台布局遮挡) | `P1` | `architecture` / `bug` / `security` / `ux` | `backend`, `console`, `web` | `fixed` | 空间列表裸露创建人 UUID 且缺部门归属自治建库与隐式可见；ACL 祖先团队递归把子部门 `owner` 抹平为 `member` 导致共治失效；`online_viewer` 含显式拒绝误杀共治管理层；RBAC 角色用户计数漏算基线角色；控制台顶栏穿透、三平面导览第 3 卡截断及缺少 OpenCloud 风格空间权限抽屉 |
| [ISS-037](#iss-037-部门跨部门空间归属与开放范围耦合导致无主空间超管建库缺部门选择目录树-404-分裂及离职交接失配) | `P1` | `architecture` / `bug` / `security` / `ux` | `backend`, `console`, `web` | `fixed` | 部门空间开放给全员或跨部门共治时缺乏多归属部门底座，管理员离职易致无主空间且离职清理遗漏主管字段、汇报线与 SCIM 退组；超管因不属任何部门无法在工作区选择归属部门建库；`ListSpaces` 与 `ListTree`/搜索等 7 处端点可见集合分裂致点击 404；控制台团队 ACL 页裸露 UUID、系统配置缺中文说明、RBAC 4 项权限未汉化及 Web 侧栏图标裁切 |
| [ISS-038](#iss-038-windows-桌面端授权绑定死锁跨端契约漂移及现代化一键安装架构缺失) | `P0` | `architecture` / `bug` / `contract` / `ux` | `backend`, `desktop-win`, `console`, `web` | `fixed` | Windows 桌面端因 Wails v3 AssetServer 缓冲 SSE、后台登录吞错、`ResolveEffective` 误清策略与 `type="url"` 校验导致授权绑定全功能卡死；跨端存在 426 版本闸口/0 字节上传/`fallbackGrant`/实时票据复用/分享缺 `files:preview`/列表裸 UUID 等多处漂移；缺少含 PE 图标清单、注册表与资源管理器绑定的现代化一键安装包 |
| [ISS-039](#iss-039-windows-桌面端-nil-切片致登录页锁死cfapi-全量模式锁目录服务提权报错及同步语义不清) | `P0` | `architecture` / `bug` / `ux` | `desktop-win` | `fixed` | Go `Snapshot()` 0 空间输出 `"spaces": null` 导致 React `setSnapshot` 抛 `TypeError` 卡死登录页；`full` 模式误绑 `CF_POPULATION_POLICY_FULL(2)` 且未连接致挂载非空空间失败、目录报「云文件提供程序未运行」；普通用户查询 Windows 服务显示 `unknown` 且安装报 `Access is denied.`；「同步」按钮仅拉取不扫描/推送本地改动 |
| [ISS-040](#iss-040-桌面端与后端同步操作枚举漂移致推送误报-403增量拉取漏同步及-0-字节上传缺-content-length) | `P0` | `contract` / `bug` | `desktop-win`, `backend` | `fixed` | 桌面端发送 `create_file`/`update_file`/`create_folder` 而后端只认 `upsert_file`/`mkdir`，导致所有新建/修改文件推送落入 `unsupported_op` 并被后端误映为 `403 desktop.forbidden`；增量拉取 `PullSpace` 漏处理后端 `mkdir`/`add`/`modify`/`restore`；0 字节文件 PUT 未用 `http.NoBody` 触发 `chunked`；`ListSpaces` 缺分页截断 |
| [ISS-041](#iss-041-web-阅读模式滚动反复重刷内嵌图片为正在加载及多处渲染风暴与交互失配) | `P0` | `bug` / `perf` / `ux` | `web`, `backend` | `fixed` | Web 端阅读长 Markdown 文档时滚动即反复将内嵌 `kanri-node://` 图片刷回「正在加载…」（`DocumentView` scrollspy 引发整树重渲染 + `MarkdownPreview` 渲染器闭包每帧重建致组件反复卸载重挂载 + `assetSrc` 拼接 `?v=Date.now()` 击穿缓存）；并伴随外链图片误带 `crossOrigin="use-credentials"` 裂图、评论/审批/PDF 预览请求与重绘风暴、`/s/:spaceId/settings` 侧栏空间失步、`SearchSnippet` 裸露实体与多处 IME 输入法回车误触 |
| [ISS-042](#iss-042-后端图片预览关闭水印误报-503内嵌图污染热点统计硬编码有效期及流式并发与内存隐患) | `P1` | `architecture` / `bug` / `reliability` | `backend` | `fixed` | 关闭 `imageWatermarkEnabled` 时 `Render()` 落入 `ErrUnsupported` 误返 503；内嵌图片复用预览会话污染热门文档浏览计数；分享附件解析不支持单段 `kanri-node://<nodeId>`；多处预览/上传有效期与内联上限硬编码；流式路由缺统一清除写超时；存在事务内对象存储 I/O、分片上传并发覆盖、OIDC `safe==nil` 降级与迁移/备份大对象全量读入内存风险 |
| [ISS-043](#iss-043-console-多处-404-契约失配运行时配置缺防覆盖与五语覆盖不全及实测界面缺陷) | `P1` | `contract` / `i18n` / `ux` | `console` | `fixed` | Console 汇报线与孤儿清理 5 处接口路径 404、`feedback` 未分配筛选参数错位、`MutationCache` 缺 401 统一处理；专属配置页与通用配置页加载失败仍可误点保存覆盖、`TypeJSON`/多行 PEM 密钥与 `float` 输入受限、仅覆盖 4/38 个命名空间翻译；实测存在顶栏快捷键未本地化、`/users` 裸露 UUID 与原始角色键、`/sync-clients` 操作列裁切与 OS 前缀重复、无路由级权限守卫及残留模板死代码 |
| [ISS-044](#iss-044-双人在线卡顿分享弹窗变形复制失败与-403-及全栈跨端契约与可靠性加固) | `P0` | `perf` / `bug` / `security` / `ux` | `backend`, `web`, `console`, `deploy` | `fixed` | 多人并发登录严重卡顿（SQLite 单池读写阻塞、热点查询缺缓存与 `json_each` 全表扫描、Yjs 逐帧落盘、SSE 缺省事件名丢帧、远端 CAS 缺读穿缓存及水印流无 ETag 协商）；分享弹窗三列错位、非 HTTPS 复制失败、明文 HTTP 分享访客 Cookie 被拒致 403 且右上角误显 5 分钟流过期而非链接有效期；同步闭环全栈多处安全、契约、隔离会话与 UI 缺陷 |
| [ISS-045](#iss-045-用户反馈-5-项评估中缺陷闭环与全栈存储数据流转身份安全契约精筛加固) | `P0` | `architecture` / `bug` / `security` / `contract` / `ux` | `backend`, `web`, `console`, `deploy` | `fixed` | 闭环 `FB-0002`（改密误报不合法）、`FB-0003`（`.mjs` MIME/SPA 兜底致 PDF.js Worker 失败及 `.doc`/`.xls`/`.et` 预览失败）、`FB-0006`（SQLite→PG 迁移 159% 计数重复与索引报错、`blob_bitrot_scrub` `4/0` 误显回滚）、`FB-0007`（含尾随空格 `.doc` 上传报错 `Failed to fetch`）、`FB-0009`（398 小文件哈希卡死无一键取消及缺一键删除）与 `Signal 0`（`/feedback` KPI 展示 `—`/`0`）；同步加固数据流转底座、S3/Redis 复用、认证/联邦/子树安全、多 Profile 对齐、备份加密与离线恢复、OpenAPI 保真门禁及 Console 全量契约与 RBAC 门禁 |
| [ISS-046](#iss-046-postgresql-性能回退修复脏目标零冲突迁移多池容灾恢复与-3-2-1-多目标加密备份架构升级) | `P0` | `perf` / `architecture` / `bug` / `dr` | `backend`, `console`, `deploy` | `fixed` | 修复 `pgdriver` `CASE WHEN jsonb_typeof` 表达式索引失配致全表扫描、`ORDER BY` 双键破坏索引排序、`MaxConns=4` 死代码、旧截断索引孤儿与 `cache_describe` 缺失；根治 `data-sqlite → gates-data-pg` `rbac-api-lists` 唯一索引冲突与 54s 串行 DDL 卡顿（528→16 RTT）及 `blob_bitrot_scrub` `382/50`；恢复 `blobGroups` 绑定/故障转移/删扩散/冷层读取、`BudgetBytes` 与诚实本地磁盘遥测；落地 `datastoreGroups` 只读副本路由、温备增量同步（`datastore_standby_sync`）、多目标 3-2-1 加密协调备份与定时恢复演练及可选 `litestream` Compose Profile |
| [ISS-047](#iss-047-wiki-内容表达与-tiptap-所见即所得升级实时运行日志与安全诊断终端组织树折叠修复在线态与细粒度审计-v2-及-github-releases-桌面端自动更新闭环) | `P1` | `feature` / `bug` / `security` / `ux` | `backend`, `web`, `console`, `desktop-win`, `deploy` | `fixed` | 修复 Console `/teams` 折叠组织树子节点展开为根节点并排、`/system` 缺 RBAC 细粒度门禁、`/acl` 切换空间未重置树状态、`/users` 详情表单残留与 4 个错误页未汉化；恢复 Web 编辑器 `draft` 草稿保留、自动保存、`?q=` 搜索定位、出链解析与 IME 防误触，并全面升级 Wiki 视觉表达与 TipTap v3 三模式编辑；修复后端 `systemupdate` 令牌明文落库、会话吊销未断 WS/SSE、未鉴权旧实时通道、HSTS 伪造与配置乐观锁竞态；新增实时脱敏日志流/安全诊断终端/AI 诊断包、用户实时在线态与操作轨迹审计 v2、计划公告横幅及 GitHub Releases 桌面/服务端自动更新闭环 |

---

## 待修复清单

当前无待修复 `open` 项。

---

## 已完成清单

### ISS-047 Wiki 内容表达与 TipTap 所见即所得升级、实时运行日志与安全诊断终端、组织树折叠修复、在线态与细粒度审计 v2 及 GitHub Releases 桌面端自动更新闭环

- **状态**：`fixed`（2026-12-21）
- **级别**：`P1`（多端体验/功能坍塌、后台排障盲区、安全与并发隐患及桌面端无法自动更新）
- **影响端**：`backend`、`web`、`console`、`desktop-win`、`deploy`
- **发现日期**：2026-12-21
- **复现现象**：
  - Web Wiki 文档阅读排版单调、缺少 Frontmatter 封面/图标/副标题/阅读时长/宽窄切换、代码块复制按钮遮挡首行、Mermaid 无缩放与源码切换、`--table-header-bg` 未定义、缺少所见即所得块级编辑器；且存在 `draft` 草稿回滚、`autoSave` 空转、`?q=` 搜索高亮未接线与全局快捷键未拦截中文 IME 组合键等早期设计回退。
  - Console `/teams` 折叠组织节点时孤儿兜底循环误将隐藏子节点提升为 `depth: 0` 根节点并排展示；`/system` 多标签页缺少写权限门禁；`/acl` 切空间未重置树组件；`/users` 切人表单残留；4 个错误页硬编码英文且 503 含死按钮。
  - 后台缺少实时运行日志流、动态日志级别调整、安全诊断命令终端与 AI Agent 排障诊断包，无法查看用户实时在线态/最近登录与细粒度操作记录。
  - 桌面端因 `desktopUpdateFeedUrl` 默认为空且 `desktopStore` 吞错返回 `null` 恒误报「已是最新」，不支持便携版 `.zip` 原子替换，CI 发布流未上传服务端 `update-feed` 且未接线桌面签名密钥。
  - 后端存在 `systemupdate.BearerToken` 明文入库、管理员吊销会话未断开实时连接、旧 `video:`/`room:` 通道未鉴权、HSTS 无条件信任 `X-Forwarded-Proto`、`runtimeconfig` 版本更新并发竞态与 `flushPendingLastSeen` SQLite 999 参数上限风险。
- **修复摘要**：
  - **全栈回退修复与安全加固**：修复 `/teams` 折叠逻辑与 5 卡删除影响网格，补齐 `/system`、`/teams`、`/acl`、`/users` 权限/状态/确认门禁与 4 错误页 5 语汉化；Web 恢复 `draft`/自动保存/`?q=`/`outgoingLinks`/IME 守卫与按需懒加载抽屉/Yjs；后端加密 `systemupdate.BearerToken` 并接入信封轮换、会话吊销联动断开实时连接、分批 `flushPendingLastSeen`、移除未鉴权旧频道并修复 `Drain()` 与热重载限流、可信代理校验 HSTS 及 `runtimeconfig` 事务锁版本更新。
  - **Web Wiki 视觉与 TipTap v3 三模式编辑**：引入 `remark-frontmatter` 与 `@tiptap/*` v3，落地无边框阅读画布、Frontmatter 封面/图标/副标题/阅读统计、默认/宽屏切换、代码块语言栏/换行/内联复制、Mermaid 居中缩放弹窗/源码切换/SVG 下载、语义 Callout 图标与自定义标题及 `WYSIWYG | Split | Markdown` 三模式无缝切换。
  - **实时运行日志、安全诊断终端与 AI 诊断包**：`system/telemetry` 增加有界脱敏内存环形缓冲区与 TTL 级别控制；新增 `domains/site/diagnostics` 域及 Console `/diagnostics` 三页签工作台（实时 SSE 日志追踪、12 条零 OS Shell 白名单诊断命令、一键复制 Markdown/JSON AI 诊断包），8 项策略支持 `system.diagnostics` 热重载。
  - **实时在线态、细粒度审计 v2 与计划公告**：`realtimehub` 追踪在线连接与端类型，`profiles` 暴露 `GET /api/v1/admin/presence/online` 并为 `/users` 注入在线态/最近登录/活跃会话数与「操作记录」页签；`audit` 扩展 v2 归属字段（IP/UA/分类/摘要/对象可读名）且保持 v1 哈希链 100% 兼容，新增 `audit.policy` 热配与 `/audit-logs` URL 深链过滤；`site.branding` 增强定时生效、级别、端定向与可关闭公告横幅。
  - **GitHub Releases 桌面与服务端自动更新闭环**：`sync.clients` 新增 7 项 GitHub Releases 源/镜像前缀/代理下载/签名策略热配与 4 个接口（含 SSRF 白名单流式下载代理）；`site/config` 自动投射默认更新源；`desktop-win` 实现诚实 5 态结果、相对服务器地址解析、HTTPS 强校验、Zip-Slip 安全便携 `.zip` 原子升级及单元测试；`.github/workflows/release.yml` 补齐服务端 `update-feed` 上传与桌面端签名密钥接线；Console `/sync-clients` 增加版本同步与分发卡片。
- **验收标准**：
  - [x] 后端全 6 Profile `extcatalog check`、`surfacecheck check`、`devgo --task vet`、`devgo --task test-l1`、`tests/arch/...`、`doccheck`（0 问题）全绿。
  - [x] Web、Console、Desktop-Win 全套契约检查、5 语种 100% i18n、ESLint、单元测试与生产构建全绿。

---

### ISS-046 PostgreSQL 性能回退修复、脏目标零冲突迁移、多池容灾恢复与 3-2-1 多目标加密备份架构升级

- **状态**：`fixed`（2026-12-21）
- **级别**：`P0`（PostgreSQL 全表扫描回退、数据库迁移阻断与 54s 卡顿、多池与容灾设计坍塌）
- **影响端**：`backend`、`console`、`deploy`
- **发现日期**：2026-12-21
- **复现现象**：
  - `data-sqlite → gates-data-pg` 在 `planning` 卡顿 ~54 秒停在 `0/11790 (0%)` 后报错 `upsert collection rbac-api-lists: datastore: duplicate key: duplicate key value violates unique constraint "idx_col_rbac_api_lists_apiPath_unique"`。
  - `blob_bitrot_scrub` 显示 `382/50 (100%) · 1.2 GB`。
  - 源码深筛发现 `pgdriver` 在 `d4d04f0` 引入 `CASE WHEN jsonb_typeof` 索引后未同步过滤/排序表达式，导致数值/布尔查询全表扫描、`ORDER BY` 无法走索引、默认池死代码锁死 `MaxConns=4`、`>60` 字符旧索引孤儿残留且 `EnsureTablesOnly` 串行 33 次清空 `_kanri_ttl_specs`；Console 无法绑定 `BlobGroups`、`BudgetBytes` 静默丢失、`DeleteStore` 可破坏未绑定组、冷层 `DeleteSourceAfter` 404、`RuntimeCfg` 未注入 `mobility.Engine` 且缺少 `datastoreGroups` 读写分离/温备同步与多目标 3-2-1 备份。
- **修复摘要**：
  - **PG 性能恢复与三驱动对齐**：共享 `pgTypedNumberExpr`/`pgTypedBoolExpr` 贯通 `indexClause`/`pgCompareExpr`/`OpIn`/`buildPGLiteralFilter` 并内联布尔字面量；`pgdriver` 缓存索引字段类型恢复单键 `ORDER BY`；修复默认 `MaxConns=25`、切换 `QueryExecModeCacheDescribe`、升级期清理旧截断索引、`replaceFast` 单载荷 `EXCLUDED.doc`、GIN `?| $N::text[]` 与慢路径 `pgx.Batch`；三驱动实现 `UpsertBatch`、`EnsureTablesOnly` 与 `TruncateCollections`；修复 `sqlitedriver` `OpNot` 与 `tx.PrepareContext`，补齐 `mongodriver` `Count` 主读偏好，为 `auditstore.chainSeq` 与 `jobs.priority` 补齐 `ValueNumber`。
  - **高速零冲突迁移与坏块计数**：`Preview` 探测目标库残留数据（`targetHasData`/`targetDocCount`/`targetCollections`），新迁移遇非空目标需显式 `overwriteTarget: true`（否则返 `409 storageadmin.target_not_empty`）并批量 `TruncateCollections(..., true)`；迁移 DDL 改用 `BatchEnsureTablesOnly`/`BatchEnsureIndexesOnly`，复制改用 `pageSize=500` + `UpsertBatch`，修复 `adaptiveBackoffIfHot` 并发竞争并节流；`blob_bitrot_scrub` 强制实测重算全量对象并新增 `avatars/`/`previews/` 断点游标与 15 分钟租约续约心跳；注入 `runtimecfg.Reader` 至 `storageadmin.engine`。
  - **多池恢复、`datastoreGroups` 与 3-2-1 加密备份**：`DeleteStore` 保护全部未绑定组并执行 `nextDoc.Validate()`；`blobHandle` 补齐 `active_standby` `PresignGet` 故障转移与 `DeleteObject` 删扩散，冷层流回退支持按需临时打开空闲池；`StoreSpec` 直存 `BudgetBytes` 并修复本地磁盘遥测口径；`Registry.Init` 启动收敛镜像拓扑；PubSub 切换正确标记 `draining`；新增 `DatastoreGroupSpec`、`dsHandle` 读写分离路由、`datastore_standby_sync` 温备同步与 `/api/v1/admin/storage/datastore-groups*`（含 `promote-standby`）；`system.backup` 与 `maintenance` 支持多目标 `targetBlobStoreIds`（展开 `BlobGroup`）、写围栏、`autoVerifyAfterBackup` 与 `backup.verify-drill`；`deploy/compose` 新增可选 `litestream` Profile 与 PG PITR 运维指南。
  - **Console `/storage` 对齐**：支持绑定并可视化 `BlobGroups`/`DatastoreGroups`，修复 `blob_replica_sync` 选择器与 `CONTROL_PLANE_RESTART_ROLES`，补齐 `targetHasData`/`overwriteTarget`、`DeleteSourceAfter`（分层）、`sourceHashes`/`targetHashes` 校验对比、存储卡容量条及全量 5 语种键。
- **验收标准**：
  - [x] 全 6 Profile `extcatalog check`、5 二进制编译、`surfacecheck`（0 破坏性变更，5 项新增）、`vet`、`test-l1`、`tests/arch`、Running Mode `/healthz` + `/readyz` 启动实测与 Console 全套门禁通过。

---

### ISS-045 用户反馈 5 项评估中缺陷闭环与全栈存储、数据流转、身份安全、契约精筛加固

- **状态**：`fixed`（2026-12-21）
- **级别**：`P0`（数据迁移损坏/报错、文件预览/上传阻断、身份/联邦/子树权限安全漏洞及全栈 DTO 契约漂移）
- **影响端**：`backend`、`web`、`console`、`deploy`
- **发现日期**：2026-12-21
- **复现现象**：
  - **线上用户反馈（评估中）与实时信号**：
    - `Signal 0`：管理控制台 `/feedback` 顶部 KPI 与后端 `/api/v1/admin/feedback/summary` 字段失配，真实返回 `open: 3, triaging: 5` 却显示 `待处理: —`、`评估 / 处理中: 0`。
    - `FB-0002`：Web 设置页修改密码无条件要求邮箱验证码且报错 `accounts.invalid_input`（「提交的账号信息不合法」），无邮件服务或未开启 2FA 时无法改密。
    - `FB-0003`：Nginx 容器缺失 `.mjs` MIME 与 `/static/` `=404` 边界，导致 `pdf.worker.min-*.mjs` 被 SPA 兜底返回 HTML 报错 `Failed to fetch dynamically imported module`；部分伪扩展名/GB18030 `.doc`/`.xls`/`.et` 预览失败。
    - `FB-0006`：`data-sqlite → gates-data-pg` 迁移先建索引后拷数、续传无真实游标致进度跳至 `11802/7420 (159%)` 并报 `upsert collection rbac-api-lists`；`blob_bitrot_scrub` 显示 `4/0 (100%)` 且误显「一键回滚」；在线切流缺少增量写捕获与写围栏。
    - `FB-0007`：上传含尾随空格的 `积分表2026年8月6日 .doc` 触发后端 4xx 时，因连接未排干、CORS 明文 HTTP 预检及缺少瞬态重试导致浏览器报原始 `Failed to fetch`。
    - `FB-0009`：批量上传 398 个小文件在前端哈希阶段卡死于 `0/398 (15–20%)` 且无法取消；预览页/文档页/目录页缺少直观的一键删除与清空回收站入口。
  - **全栈深层底座筛查**：`outboundhttp` `observedTransport` 遮蔽 `s3driver` `ResponseHeaderTimeout` 克隆；`system/dependency` 重配 S3/Redis 报永久 `duplicate dependency operation`；`observedBlobStore` 丢弃 `PartUploader`/`Mover`；`pgdriver` 索引名截断、`\u0000` NUL 字节与 `jsonb_typeof` 隐患；SAML/OIDC/LDAP/Passkeys/SCIM/`federation_guests`/子树删除/服务账号 `AuthPAT` 绕过；`asyncworker`/`realtimegateway`/`datamaintain` 多 Profile 装配缺失；定时备份与离线恢复缺失；OpenAPI 缺 `requestBody` 守卫及 Console 多处 DTO/RBAC/确认弹窗/状态诚实度与打包体积问题。
- **修复摘要**：
  - **底座、传输、依赖复用与存储引擎**：`outboundhttp` 新增 `Unwrap()`/`CloneTransport` 使 `s3driver` `ResponseHeaderTimeout` 生效；`dependency` 新增 `ReusableFactory`/`OpenReusable` 消除重配冲突；`storage` 新增 `EnsureTablesOnly`/`EnsureIndexesOnly`、`TopologyDocument.Revision` 集群镜像与零稳态开销的 `DatastoreCaptureCoordinator`（`BeginDatastoreCapture` + `AcquireWriteFence`）；`observedBlobStore` 透传 `PartUploader`/`Mover`；`blobHandle.CompleteMultipart` 补齐 `syncWrite` 复制；`pgdriver` 实现 51+8 字节哈希索引名、`marshalPGJSON` 剥离 `\u0000` 及 `jsonb_typeof` 守卫；`webpolicy` 支持明文 HTTP 同主机预检；`http.extension` 以 `atomic.Bool` 消除数据竞争。
  - **数据流转、多池读回退、发件箱与备份恢复**：`storageadmin` 排除 `storage_mobility_jobs`、先表后拷再索引、JSON Keyset 断点续传（记录 `ProcessedBytes` 与即时 `StatusCopying`）、集成增量写捕获与写围栏切流、同步迁移 `avatars/` 与 `previews/`、修复 `VACUUM INTO` 顺序与递归 PII 脱敏、补全 `blob_bitrot_scrub` 真实进度与失败语义，并在 DTO 暴露 `canPause`/`canResume`/`canCancel`/`canCutover`/`canRollback`；`blobs` 实现 `blob_placements` 多池读回退、单次中继内联 SHA-256（跳过 S3 回读）及 4xx 前 256 KiB 有界排干；`domainevents` 新增 `ProfileScope`/`ExpectedListeners` 与租约心跳续期；`maintenance`/`maintenanceadmin`/`cmd/data-maintenance` 补齐分块 AES-256-GCM 备份加密、流式路由超时、定时备份 `backup.scheduled` 及离线 `data-maintenance restore`；`observability` 支持内网 HTTP OTLP 收集器与动态原子采样率；`runtimeconfig` 支持 7 个分域委派配置权限与新热配参数。
  - **身份、联邦、Passkey、预览、上传与全量安全**：`security.login` 新增 `requireEmailVerificationOnPasswordChange`（默认 `false`）与 `requireMfaOnPasswordChange`（默认 `true`），改密区分 `accounts.totp_code_required`/`accounts.verification_code_required`/`accounts.password_unchanged` 并无条件校验密码策略；加固 SAML/OIDC/LDAP/SCIM/`federation_guests`/Passkey RPID 与会话绑定 `IssueSessionStepUpGrant`，全量 14 个域将 `AuthPAT` 升级为 `IsScopedToken()`；`spaces` 对删除/批量删除/清空回收站实施全子树 fail-closed ACL/保留/锁校验；`docconverter` 增加魔数嗅探、GB18030/HTML/XML `.doc`/`.xls`/`.et` 兼容、安全 Gotenberg 文件名及 422/502/504 五语映射；`dlp` 替换 leak-free ClamAV 客户端与邮件冷却；`feedback` 补齐 `unassigned` 汇总、重开清空 `closedAt`/`resolvedAt` 与事件通知。
  - **容器交付、Web 端与 Console 全量契约对齐**：`deploygen` 与 `deploy/proxy/nginx.conf` 补齐 `.mjs` MIME、`/static/` `=404` 不可变缓存及入口 `no-store`；Web 改用 Vite `?worker&url`、`.et` 表格/回退、三模式改密与 `<PasswordPolicyChecklist>`、池化 `hash-wasm` + 分批 `<=400` 预检 + 25 文件流式微批可取消/可重试上传与虚拟滚动队列、`<=200` 分片批量删除与一键删除/清空回收站；Console 修复 `/feedback` 5 卡 KPI 与 `/storage` 12 态进度/错误详情/回滚门禁，对齐 `/system`/`/teams`/`/sync-clients`/`/users`/`/rbac` DTO，补齐 10+ 页面写权限门禁与 4 处二次确认，移除 `queryKey` 令牌明文、统一 401 与 `?redirect=`、懒加载语言包并清理 27 个死文件；新增 `tests/arch/openapi_fidelity_test.go` 守卫与全 6 Profile 装配对齐。
- **验收标准**：
  - [x] 后端全 6 Profile `extcatalog check`、5 个 `./cmd/...` 可执行程序编译、`surfacecheck check`（0 破坏性变更）、`devgo --task vet`、`devgo --task test-l1`、`tests/arch/...`（含新 OpenAPI 保真守卫）与 `devgo --task doccheck`（0 问题）全绿（外部 PostgreSQL/MongoDB 在线集成套件未在本地执行）。
  - [x] Web（`api:check`/`site-config:check`/`test:i18n` 1476/1476/ESLint 0 错/Vitest/Vite+PWA 构建）与 Console（`api:check`/`test:i18n` 2669/2669/ESLint 0 错/`knip`/Chromium 33 文件 100 用例/Vite 构建）全绿。

---

### ISS-044 双人在线卡顿、分享弹窗变形/复制失败与 403 及全栈跨端契约与可靠性加固

- **状态**：`fixed`（2026-12-19）
- **级别**：`P0`（多人并发性能雪崩、明文 HTTP 分享预览 403 阻断及全栈一致性缺陷）
- **影响端**：`backend`、`web`、`console`、`deploy`
- **发现日期**：2026-12-19
- **复现现象**：
  - 双人同时在线时操作明显卡顿（单超管使用不明显）：嵌入式 SQLite WAL 共用单连接读写互锁；`auditstore` 空闲每秒全表扫未封链记录；非超管高频触发 `teams` 组织上下文、`acl` `ArrayContains` 全扫与 `spaces` 节点计数未缓存；`runtimeconfig.SharePolicy` 绕过缓存；远端对象存储缺受限读穿缓存且已登录水印流无 ETag/304；Yjs 协同逐帧同步写库且缺 WS Ping 心跳；SSE 命名事件导致前端 `onmessage` 丢帧且单次失败永久降级。
  - 分享弹窗表单三列高度错位、内容溢出无滚轴；在明文 HTTP（如内网 IP）下直接调用 `navigator.clipboard.writeText` 抛出未捕获异常；分享落地页因 `kanri_share_visitor` 硬编码 `Secure` 被浏览器拒收导致 `/storage/preview/{token}` 403，且顶栏错误展示 5 分钟流令牌过期时间而非 7 天链接有效期，分享文件夹 ZIP 打包未走完整 `withShareView` 校验；`MySharesView` 在无明文 token 时伪造无效 `/s/...` 链接。
  - 全栈复查同步发现：Console 与 Web 共享 `kanri_session` 互踢、`users` 批量限制误传 `durationSeconds` 且角色按钮检查旧权限码 `admin.rbac.assign`、SAML 缺 `samlMetadataUrl` 输入、2FA 绑定缺二维码与恢复码下载、注册策略页拉取失败未禁用保存、AI 搜索未实时复核存活/祖先与预览权、审批提交未快照空间管理员、评论编辑漏鉴权与 `@提及` 重算、Webhook 更新误返密文且投递日志无 TTL、`sync/desktop` 回滚漏守卫且游标缺 `headRevision`、OIDC/SAML 回调易受 `X-Forwarded-Host` 污染。
- **修复摘要**：
  - **并发底座与实时链路**：SQLite WAL 拆分为单连接写池（`_txlock=immediate`）与并发只读池（`query_only=ON`）；`auditstore` 引入原子脏标记消除空闲全扫；`blobs` 新增基于 `otter/v2` 的有界远端 CAS 读穿缓存（热配 `casReadCacheMaxMb`/`casReadCacheMaxObjectKb`）及已登录水印流 ETag/304（热配 `preview.renderer.watermarkedCacheMaxAgeSeconds`，分享流保持 `no-store`）；`teams`/`acl`/`spaces`/`runtimeconfig`/`sync/desktop` 消除热路径全扫并补齐缓存与 30s 合并写；`locks` 实现 Yjs CRDT 异步批量压缩刷盘（`collabFlushIntervalMs`）与 WS Ping 心跳（`collabHeartbeatSeconds`）；`gateway` SSE 支持 `?envelope=message`，Web `RealtimeClient` 动态订阅当前空间、60s 冷却恢复 WS 并对自动刷新 300ms 防抖；同步修复编辑器协作草稿冲突、`ResizeObserver` 抖动、peer 列表抖动与 rAF 节流。
  - **受控分享与明文 HTTP/会话隔离**：`PlainHTTPCookiePolicy` 将 `AUTH_SESSION_COOKIE_SECURE=false`（仅 `proxy` 模式非 HTTPS）贯通至访客 Cookie `kanri_share_visitor_local`；`sessionguard` 通过 `X-Kanri-Surface: console` 严格隔离 `kanri_console_session`；`deploygen` 补齐 `Host $http_host` 与 `--trusted-proxies=auto`；`spaces` 区分 `expiresAt`（链接有效期）与 `streamExpiresAt`（流令牌有效期），以 `secrets.envelope` 加密保存分享令牌并按 `site.portal.allowTokenRevealAfterCreate`（默认 `true`）授权列表复现复制，加固分享 ZIP 归档与派生签名密钥；Web/Console 统一替换全部裸 `navigator.clipboard` 为 `copy-to-clipboard` 降级封装，加固 Dialog 滚动与 `ShareModal` 排版并移除 `MySharesView` 伪链接。
  - **全栈跨模块一致性与 Console/Web 修复**：`ai/assistant` 批量复核实时节点并按 `preview` 裁剪片段、`DeleteNodeChunks` 级联清理子树；`acl.ListSpaceManagers` 纳入团队与共治管理者、`approvals` 快照默认审批人并修复 `DepartmentOwner` 回退；`accounts` 交互登录与引导统一走 `SessionTTL()`；`comments.Update` 补齐 `preview` 校验与 `@提及` 重算；`webhooks` 更新解密密钥并新增 `deliveryRetentionDays` TTL；`sync/desktop` 回滚补全守卫并批量水合 `headRevision`；`federation` 优先采用 `site.branding.publicBaseUrl` 并校验转发头；Console 修复 `/users` 权限码与 `expiresAt` 契约、`enroll-factor` 二维码/下载、`providers-tab` SAML 元数据 URL、`registration-tab` 失败禁存、活跃用户移交筛选、DLP 实时状态条、暗色图表提示与弹窗/抽屉排版，Web 修复侧栏/差异对齐、Passkey 环境门禁与登出清缓存。
- **验收标准**：
  - [x] 后端 `devgo --task test-l1`、`surface-check`、全部 21 个受影响模块 `go vet` + `go test -count=1`、全 6 Profile `extcatalog check` 及 5 个可执行命令编译全绿（L3 外部 MongoDB 副本集测试未在本地执行）。
  - [x] Web `api:generate`/`site-config:generate`/`test:i18n`（1451/1451）/ESLint（0 错）/Vitest 44 文件 180 用例/`vite build` 与 Console `api:generate`/`test:i18n`（2628/2628）/ESLint（0 错）/Chromium 33 文件 97 用例/`vite build` 全绿。

---

### ISS-043 Console 多处 404 契约失配、运行时配置缺防覆盖与五语覆盖不全及实测界面缺陷

- **状态**：`fixed`（2026-12-17）
- **级别**：`P1`（管理控制台 API 契约失配、配置误覆盖风险与全量五语种覆盖补齐）
- **影响端**：`console`
- **发现日期**：2026-12-17
- **复现现象**：
  - 员工汇报线查询/修改/交接与存储孤儿清理共 5 处请求路径与后端 OpenAPI 失配返回 404，意见反馈未分配筛选误传 `unassigned` 而非 `assigneeAccountId=__unassigned__`，变更请求遇 401 未统一走会话失效处理。
  - 运行时配置页与 AI/Identity/DLP 专属配置页在拉取失败时未禁用保存按钮，存在用空草稿覆盖服务端配置风险；`float` 缺 `step="any"`、多行 `.p8`/JSON 密钥挤在单行密码框、`TypeJSON` 字段无法编辑；38 个命名空间 475 项热配中仅 4 个有五语种标签。
  - 实测界面发现顶栏 `Search ⌘ K` 未本地化且在 Windows 仍显示 `⌘`、`/users` 主表裸露 36 位 UUID 与原始角色键、`/sync-clients` 表格横向溢出裁切操作列且重复展示 `windows Windows 11`、直达无权路由缺少前端 403 守卫、侧栏 18 项分 2 组过长并残留 6 个模板死文件。
- **修复摘要**：
  - **契约与状态层**：`admin-api.ts` 接入 `openapiPath` 绑定 `api-generated.d.ts` 修复全部 5 处 404 与反馈未分配筛选，水合 `ReportingLine` 展示经理/主部门/直属下级；`api-client.ts` 与 `query-client.ts` 补齐 `MutationCache` 401 处理与错误文案本地化；Context Provider（Direction/Font/Search）全面 `useMemo`/`useCallback` 稳定化；`/spaces`、`/system`、`/feedback` 接入 TanStack Router 查询参数同步，移除 `window.history.replaceState`。
  - **配置安全与全量 475 字段五语种覆盖**：`RuntimeConfigPanel`、`AiConsolePage`、`IdentityConsolePage` 与 `DlpCenterPage` 统一在配置加载失败时禁用保存并提供重试，同步刷新 `publicSiteConfigQuery` 与版本历史；补齐 `ai.assistant` 缺失 3 项字段、`float` `step="any"`、`TypeJSON` 编辑器与多行密钥显隐文本域；补全全部 38 个命名空间、475 个字段与 39 组枚举选项的 5 语种（`en`/`zh-Hans`/`zh-Hant`/`ja`/`ko`）100% 翻译对齐。
  - **导航重组、路由守卫与 UX 修复**：侧栏 18 项重组为 4 大领域分组并与 `AuthenticatedLayout` 共享单真源 `ROUTE_PERMISSIONS`（无权直达呈现本地化 403 页）；修复 `Search`/`CommandMenu` 本地化与平台快捷键、`/users` 移除主表 UUID 并本地化内置角色、`/sync-clients` 表格增加 `overflow-x-auto` 与 OS 去重及策略徽标本地化、`RoleAssignmentsSheet` 补齐分页与错误重试，删除 6 个模板死文件并补齐 IME 保护。
- **验收标准**：
  - [x] `console` `api:check`、`eslint`（0 错）、`i18next-cli`（5 语种 100% 2627/2627 键）、Vitest 真实浏览器测试 33/33 文件 97/97 用例（含 `audit-hardening.test.tsx`）与 `vite build` 全绿。

---

### ISS-042 后端图片预览关闭水印误报 503、内嵌图污染热点统计、硬编码有效期及流式并发与内存隐患

- **状态**：`fixed`（2026-12-17）
- **级别**：`P1`（预览主链路故障、分析失真与多处高并发/大对象可靠性隐患）
- **影响端**：`backend`
- **发现日期**：2026-12-17
- **复现现象**：
  - 当空间开启水印但关闭 `imageWatermarkEnabled` 时，`preview/renderer` `Render()` 对 PNG/JPEG 图像落入底部 `ErrUnsupported` 返回 503。
  - Markdown 内嵌图片反复请求 `/preview-session` 导致 `GetTopAnalytics` 热门文档浏览量被图片严重刷高且包含已删除空间；部分导入文档使用单段 `kanri-node://<nodeId>` 未被分享附件扫描识别；缩略图缺 `ETag`/`304`；流令牌/分片会话/预签名 URL 有效期与内联文本上限硬编码。
  - 后端系统审计还暴露：流式路由需手写清超时、OIDC `safe==nil` 回退原生无超时 `http.Client`、`DoWithPolicy` 每次新建 `Transport` 泄漏连接池、分片 `AckUploadPart` 并发覆盖与 `CompleteUploadSession` 缺状态 CAS、事务内调用对象存储读取分享附件、多处 DB 游标漏查 `rows.Err()`、ClamAV 扫描泄漏协程、以及迁移/备份大对象全量 `io.ReadAll` 进内存。
- **修复摘要**：
  - **预览、统计与动态配置底座**：`preview/renderer` 修复 `imageWatermarkEnabled=false` 直出原图（`UseOriginalPDF=true`），缩略图支持 SHA-256 `ETag`/`If-None-Match`（`304`）与热配 `cacheMaxAgeSeconds`；`spaces` 新增 `POST .../preview-session?purpose=view|embed`（`embed` 不计入热门浏览）、合并重复祖先查询、兼容单段 `kanri-node://<nodeId>`、`GetTopAnalytics` 过滤已删空间并新增 `library.spaces.maxInlineTextBytes`；`storage.quotas` 新增 `streamGrantTtlSeconds`/`uploadSessionTtlSeconds`/`partUrlTtlSeconds` 热配，并通过 `/api/v1/site/config` 投影前端消费。
  - **并发、事务、流式与内存加固**：`system/http` 路由对 `Streaming: true` 统一通过 `http.NewResponseController` 清除读写超时；`outboundhttp` 缓存策略传输池并强制 32MiB 默认读取上限；`federation` OIDC `safe==nil` 改 fail-closed；`blobs` 集群模式强制校验 `STORAGE_SIGNING_SECRET`、`AckUploadPart` 加事务行锁、`CompleteUploadSession` 增加 `"open"→"completing"` 原子 CAS 与失败回滚、`StatBlobs` 先获信号量再起协程；`spaces` 全部 5 处写路径在 `WithinTx` 前预加载分享附件；`dlp` 修复 ClamAV 协程泄漏与探活超时；`sqlitedriver`/`pgdriver` 补全 `rows.Err()`；`gateway` 清理空房 `presenceLastSent`、`siem` DLQ 失败保留游标、`locks` 移出锁内 `Subscribe`、`runtimeconfig` 加 `LockForUpdate`、`s3driver` 关闭克隆传输池；`blob_handle`/`blob_exec`/`datastore_exec`/`backup` 全部改临时文件落盘与 `_id` 键集分页。
- **验收标准**：
  - [x] 全部 17 个受影响后端模块单测、`TestRenderImageWatermarkDisabledUsesOriginal`、`TestSingleSegmentAttachmentURIAndEmbedPurpose`、`extcatalog check`（全 6 Profile）、`surfacecheck` 与 `tests/arch` 静态门禁全绿。

---

### ISS-041 Web 阅读模式滚动反复重刷内嵌图片为「正在加载…」及多处渲染风暴与交互失配

- **状态**：`fixed`（2026-12-17）
- **级别**：`P0`（文档阅读核心体验严重阻断及全站多处同类渲染/请求风暴）
- **影响端**：`web`、`backend`
- **发现日期**：2026-12-17
- **复现现象**：
  - 在阅读长 Markdown 文档（如 `资料库入门教程.md`）时，每滚动一次页面，文档中所有 `kanri-node://` 图片即瞬间闪回 `正在加载...` 并重新请求 `/preview-session` 与图片流，而编辑模式分栏预览完全正常。
  - 根因三重叠加：`DocumentView` 将 `activeHeadingId`（滚动监听状态）存在父组件导致每次滚动触发整个 `DocumentView` 重渲染 → `MarkdownPreview` 在组件函数体内内联定义 `components={{ img, a, ... }}` 与 `remarkPlugins`/`rehypePlugins` 导致每次渲染组件类型身份变化、React 卸载重建全部 `<MarkdownNodeAttachment>` → `assetSrc` 又给签名 `/api/` 链接强拼 `?v=Date.now()` 彻底击穿浏览器缓存。
  - 同类全站扫描同步定位：外部图片误设 `crossOrigin="use-credentials"` 导致无 CORS 图床裂图、`SecureAttachmentGallery` 每次敲字重拉缩略图、`ApprovalsDrawer` 未接入 React Query、`PdfCanvasViewer` 连续滚动观测抖动与搜索敲字重绘整页 Canvas、`OfficeDocumentViewer` 重复触发渲染、`PresentationSlideViewer` 劫持 `Ctrl+F` 且全屏丢失水印、`AppLayout` 进入 `/s/:spaceId/settings` 时左侧空间切换器不同步、`SearchSnippet` 原样暴露 `&gt;` 与 `kanri-node://`、`DocumentView` 保存后双请求闪屏、脚注 `#user-content-fn-*` 跳转失配及多处缺少中文 IME 输入法保护。
- **修复摘要**：
  - **消除滚动重刷根因**：`MarkdownPreview.tsx` 将全部元素渲染器提升为模块级稳定组件并共享 memo 化 `MarkdownPreviewRenderContext`，静态化 `MARKDOWN_COMPONENTS`/`REMARK_PLUGINS`/`REHYPE_PLUGINS`；`MarkdownNodeAttachment.tsx` 迁移至 `@tanstack/react-query` 按动态 `streamGrantTtlSeconds` 缓存并传 `purpose: 'embed'` 与 `AbortSignal`，出错自动单次续票；`assetSrc.ts` 停止对 `/api/` 签名流追加 `?v=Date.now()` 并通过 `isKanriApiUrl` 仅对同源/后端流附加 `crossOrigin="use-credentials"`；`DocumentView.tsx` 抽出独立 `<DocumentTocDesktopPanel>`/`<DocumentMobileTocDropdown>`/`<DocumentMobileTocDrawerPanel>` 隔离滚动高亮状态，编辑保存经 `lastLocallySavedVersionRef` 消除双拉闪屏。
  - **同类问题一并闭环**：`SecureAttachmentGallery` 与 `ApprovalsDrawer` 迁移至 React Query；`AttachmentDropComposer` 修复对象 URL 泄漏与并发硬顶；`PdfCanvasViewer`/`OfficeDocumentViewer`/`PresentationSlideViewer`/`SpreadsheetPreviewViewer` 解决观测抖动、搜索重绘、全屏水印丢失与动态策略接线；`NodeWorkspaceView` 后台刷新不卸载视图；`AppLayout` 同步路由 `spaceId`；`SearchSnippet` 解码实体并净化 `kanri-node://`；`WatermarkShield` 缩小 `MutationObserver` 观测面并放行外部弹窗输入框 `Ctrl+C`；全站输入回车补齐 `isComposing` 保护。
- **验收标准**：
  - [x] `web` `api:check`、`site-config:check`、`test:i18n`（5 语种 100%）、`eslint`（0 错）、Vitest 44/44 文件 179/179 用例（含 `stabilityAndCaching.test.tsx`）与 `tsc -b && vite build` 全绿。

---

### ISS-040 桌面端与后端同步操作枚举漂移致推送误报 403、增量拉取漏同步及 0 字节上传缺 Content-Length

- **状态**：`fixed`（2026-12-17）
- **级别**：`P0`（桌面端核心双向推送与增量拉取契约断层）
- **影响端**：`desktop-win`、`backend`
- **发现日期**：2026-12-17
- **复现现象**：
  - 空间拥有者在本地新建文件（如 `VPN使用教程/xxx.txt`）后点击「推送选中的 1 项改动」，报错 `kanri api (403 desktop.forbidden): 您没有权限执行该同步操作`。
  - 全链路 20+ 接口过筛子发现：桌面端扫描器发送 `"create_file"` / `"update_file"` / `"create_folder"`，而后端 `PlanSyncPush` 仅接受 `"upsert_file"` / `"mkdir"` / `"move"` / `"delete"`，将前者落入 `deniedOps`（`reason: "unsupported_op"`），随后 `CommitSyncPush` 统一映射为 `403 desktop.forbidden`；反之增量拉取 `PullSpace` 漏处理后端 `/sync/changes` 实际发出的 `"mkdir"` / `"add"` / `"modify"` / `"restore"`；上传 0 字节空文件时未传 `http.NoBody` 触发 Go `net/http` 分块编码；`ListSpaces` 未翻页截断于 20 个空间。
- **修复摘要**：
  - **桌面端双向枚举统一与 0 字节修复**：`desktop-win/internal/engine/engine.go` 新增 `toWirePushOps` 将内部 UI diff 枚举规范映射为后端 OpenAPI 枚举（`mkdir`/`upsert_file`/`move`/`delete`）；`CommitSpacePush` 遇到 `plan.DeniedOps` 立刻回写状态并透出真实 `path: reason` 错误；`PullSpace` 全面覆盖 `"mkdir"` / `"add"` / `"modify"` / `"restore"` / `"upsert_file"` / `"move"` / `"delete"`；`transfer.putFileWithGrant` 在 `sizeBytes == 0` 时传 `http.NoBody` 显式发出 `Content-Length: 0`；`api.Client.ListSpaces` 支持 `pageSize=100` 自动翻页；前端 `PendingDiffView.tsx` 兼容全量 wire op 徽标。
  - **后端别名兜底与错误分类修正**：`sync/desktop` `toPushOps` 兼容旧别名映射，`spaces` `CommitSyncPush` 将纯输入校验类 `deniedOps` 映射为 `ErrInvalidInput`（422）而非 `ErrForbidden`（403）。
- **验收标准**：
  - [x] `desktop-win` 契约单测严格校验 `PlanPush`/`CommitPush` 仅接受 `mkdir`/`upsert_file`/`move`/`delete`，增量 `PullSpace` 覆盖 `mkdir`/`add`/`modify`，0 字节上传验证 `Content-Length: 0` 且无 `chunked`。
  - [x] `backend` `sync/desktop` 与 `spaces/internal/store` 单测及 `doccheck`（78 篇受控文档 0 问题）全绿。

---

### ISS-039 Windows 桌面端 nil 切片致登录页锁死、CFAPI 全量模式锁目录、服务提权报错及同步语义不清

- **状态**：`fixed`（2026-12-17）
- **级别**：`P0`（桌面端登录跳转阻断、本地同步目录不可访问及全量挂载失败）
- **影响端**：`desktop-win`
- **发现日期**：2026-12-17
- **复现现象**：
  - 浏览器授权成功后底层引擎已写入 `signedIn: true`，但因 0 挂载空间时 Go `Snapshot()` 序列化出 `"spaces": null, "activeTransfers": null`，前端 `desktopStore.setSnapshot` 取 `snap.spaces[0]` 抛 `TypeError` 且被轮询吞掉，界面永久停在「正在等待浏览器授权回调」。
  - 首次挂载含数据的空间选择「全量本地保留」报错失败，且挂载目录在资源管理器双击弹出「无法访问，云文件提供程序未运行（`ERROR_CLOUD_FILE_PROVIDER_NOT_RUNNING`）」：根因是 `winint_windows.go` / `cfapi_ondemand_windows.go` 将 `PopulationPrimary` 误写为 `2`（`CF_POPULATION_POLICY_FULL` 而非 `3 = ALWAYS_FULL`），且 `full` 模式仍调用 `CfRegisterSyncRoot` 打上 `0x9000101a` 重解析点却不连接提供程序。
  - 设置页「Windows 后台同步服务（`kanri-syncd`）」因非管理员调用 `SC_MANAGER_ALL_ACCESS` 恒显示 `unknown`，点击「安装服务」直接弹英文 `Access is denied.`。
  - 刷新/同步按钮仅调用 `pullSpace`（单向拉取云端），未扫描或推送本地改动，且挂载弹窗默认路径空白未与侧边栏 `%USERPROFILE%\Kanri` 联动。
- **修复摘要**：
  - **Go/React 零 `null` 切片契约**：`Engine.Snapshot()`、`ListAvailableSpaces`、`ListSpaceBatches`、`ScanSpacePending`、`PlanSpacePush` 全部初始化非 `nil` 切片；前端 `desktopStore.normalizeSnapshot` 与 `bridge.ts` 增加数组防御归一化，`App.tsx` 首屏失败展示显式错误与重试按钮。
  - **CFAPI 架构修正与自愈**：修正 `CF_POPULATION_POLICY_ALWAYS_FULL = 3` 与 `CF_HYDRATION_POLICY_ALWAYS_FULL = 3`；明确「全量本地保留（`full`）」使用 100% 纯净原生 NTFS 文件夹（绝不注册 CFAPI，并在 `Engine.Start` / `MountSpace` / 切回 `full` 时自动调用 `UnregisterRoot` 清除历史残留重解析点与 `FILE_ATTRIBUTE_OFFLINE` 属性）；`MountSpace` 初始拉取失败自动事务回滚 `mounted_spaces`；`on_demand` 切回 `full` 先实体化文件再卸载重解析点。
  - **Windows 服务只读查询与原生 UAC 提权**：`QueryServiceStatus()` 改用最小权限 `SC_MANAGER_CONNECT` + `SERVICE_QUERY_STATUS`，非管理员准确显示 `not_installed`/`stopped`/`running`；安装/启停/卸载在非管理员进程自动调用 Win32 `ShellExecuteExW("runas")` 唤起 UAC 提权；设置页将服务卡片归入可折叠「高级：无人值守系统服务」并附中文说明（明确日常个人 PC 由开机自启托盘自动同步）。
  - **双向同步语义与挂载 UX 升级**：新增 `Engine.SyncSpace` 与 `/api/desktop/spaces/sync`（拉取云端 → 扫描本地 → 自动模式推送 / 手动模式提示待提交数），挂载弹窗自动预填 `%USERPROFILE%\Kanri\<空间名>` 并附模式说明，全量模式隐藏无关的「释放本地空间」按钮，五语种 100% 对齐。
- **验收标准**：
  - [x] `TestSnapshotJSONNeverEmitsNullSlices`、`TestHydrationPolicyEnforcementAndDehydrateHydrate`、`TestSyncSpaceBidirectionalManualAndAutoAndMountRollback` 与 `desktop-win` 全量 Go 单测全绿。
  - [x] `desktop-win/frontend` `eslint`、`i18next-cli`（5 语种 100%）、Vitest 5/5（含 `spaces: null` 回归测试）与 `vite build` 全绿。
  - [x] 真机验证：`D:\workspace\kanri\tech` 残留 `0x9000101a` 重解析点自动清除可直接打开；真实线上空间全量挂载拉取 9.2MB `.docx` 及本地新建文件双向推送全链路通过；非管理员查询服务返回 `not_installed` 而非 `unknown`。

---

### ISS-038 Windows 桌面端授权绑定死锁、跨端契约漂移及现代化一键安装架构缺失

- **状态**：`fixed`（2026-12-17）
- **级别**：`P0`（桌面端核心授权与绑定主流程不可用、跨端协议/权限/存储契约漂移及桌面分发安装底座缺失）
- **影响端**：`backend`、`desktop-win`、`console`、`web`
- **发现日期**：2026-12-17
- **复现现象**：
  - 用户在 Windows 安装便携包 `kanri-desktop.exe` 后无法完成授权与设备绑定，界面卡死：Wails v3 Windows `AssetServer` 会缓冲整个 HTTP 响应导致 `/api/desktop/events` SSE 永不推送；`StartBrowserLogin` 后台协程静默丢弃 `WaitAndExchange` 与 `finalizeLogin` 错误；`ResolveEffective` 在服务端未投影 `authSessionTtlSeconds` 时整块覆盖全部布尔策略；`OnboardingView` 预填 `https://` + `type="url"` 导致明文 HTTP/IP 地址无法提交。
  - 全链路深度代码审计发现多处跨端一致性缺陷：后端未在 `/api/v1/site/config` 投影 `authSessionTtlSeconds`/`desktopTokenExpiryDays`/`planTtlMinutes`/`desktopDownloadUrl`，未强制校验 `desktopMinAppVersion`（426），`planPush` 误拒 0 字节文件（如 `.gitkeep`）且缺 S3 `fallbackGrant` 透传，桌面默认 scope 缺失 `files:preview` 导致资源管理器右键分享 403，客户端列表裸露账号/空间 UUID；桌面端存在实时 SSE 复用一次性票据、事件字段 `event`/`type` 失配、`TreeNode.UpdatedAt` RFC3339 解析失败、伪造分片 ETag、`AppVersion` 硬编码 `"0.1.0"` 及 `AlwaysOnTop: true` 遮挡浏览器等问题；Console `sync.clients` 35 项运行期配置缺少五语种本地化标签与枚举文案。
  - 原交付物仅为裸 `.zip` 便携包，缺少嵌入式 PE 图标/版本/PerMonitorV2 DPI+LongPath 清单、默认零 UAC 每用户一键安装向导、自定义安装目录、Windows 注册表绑定（`kanri://` URI 协议、`App Paths`、`Uninstall`、资源管理器左侧导航栏固定、AUMID 原生 Toast 通知与干净卸载）。
- **修复摘要**：
  - **后端底座与动态策略升级**：在 `sync/desktop` 新增 `desktopDownloadUrl` 热配（共 35 项）、`installationId` 幂等设备去重、`golang.org/x/mod/semver` 426 `desktop.client_outdated` 最低版本强制拦截、`files:preview` 默认桌面授权 scope、`planPush` 支持 0 字节文件与 S3 `fallbackGrant` 透传，以及零 N+1 批量水合 `accountName`/`accountUsername`/`spaceNames`；在 `site/runtimeconfig` 补齐 4 项 `data.sync` 公开字段并同步 OpenAPI 与 `surface-lock.json`。
  - **桌面端内核与 Windows 原生集成重构**：建立 `internal/winint/os_register*` 单真源注册模块（AUMID、GPO/安装器 `ServerUrl` 预配置、`kanri://` 协议、`App Paths`、Explorer 导航栏固定、COM AUMID 快捷方式、`--post-install`/`--pre-uninstall`/`--repair-integration`）；以 Wails v3 ES Module 原生事件总线（动态 `import('/wails/runtime.js')` `Events.On`，严禁在 WebView2 下退回阻塞 SSE，并对 `/api/desktop/*` 强制 `Cache-Control: no-store`）+ `pkg/services/notifications` 原生 Toast 替代阻塞 SSE；`RegisterClient` 实现向后兼容双自动降级（兼容旧版 `DisallowUnknownFields()` 剥离 `installationId`，并在残留已吊销 `clientId` 返回 401/403 时自动签发新设备 ID，后端 `store.RegisterClient` 亦同步防自锁）；`finalizeLogin` 使用隔离 `loginClient` 且 PAT/手动码登录前主动取消在途浏览器协程；修复 `ResolveEffective` 逐字段兜底、`FlexTimestamp`、`NormalizeServerURL`、实时 SSE 新票据与 `event` 映射、`putBytesWithGrant` JSON ETag 读取、CFAPI HRESULT 错误透出、多账号 Named Pipe IPC 路由（含 `/v1/uri` 与 `/v1/quit`）、`golang.org/x/mod/semver` 与安装器感知自动更新；升级前端主题切换、PAT 显示/隐藏与前缀校验、授权轮询/报错/复制链接/取消与 Windows 集成状态一键修复卡片（5 语种 100% 齐平）。
  - **现代化一键安装包与 CI 发布流水线**：新增 `internal/winresgen`（基于 `github.com/tc-hib/winres` 生成多分辨率 `kanri.ico` 及含图标/版本/DPI/长路径清单的 `.syso`）；升级 `cmd/kanri-pack`、NSIS 3.x 安装器（默认 `%LOCALAPPDATA%\Programs\Kanri Desktop` 零 UAC、自定义目录、组件勾选、WebView2 校验、静默 `/S /D= /SERVER= /AUTORESTART` 与干净卸载）、WiX v4 企业 MSI 及 `.github/workflows/release.yml` 自动产出 `KanriDesktop-Setup-<ver>-amd64.exe` 与签名更新源。
  - **Console 与 Web 齐平**：重新生成 `openapi.generated.json`、`site-config.generated.d.ts` 及双端 TS 类型；Console `/sync-clients` 渲染水合员工名/空间名与最低版本策略摘要，并补齐 `sync.clients` 全部 35 项热配的五语种标签/说明/枚举；Web 设置页展示挂载空间徽标并在配置 `desktopDownloadUrl` 时提供一键下载 Windows 安装包入口。
- **验收标准**：
  - [x] `backend`: `sync/desktop`、`site/runtimeconfig`、`tests/arch`、`surface-check`、`vet`、`doccheck` 全绿。
  - [x] `desktop-win`: Go 全量单测（含新增 `api`/`config`/`realtime`/`transfer`/`updater`/`winresgen` 回归测试）与前端 `lint`、`test:i18n`（176 键×5 语种 100%）、Vitest、`build` 全绿。
  - [x] `console` 与 `web`: `api:check`、`site-config:check`、`lint`、`test:i18n`（5 语种 100%）、`knip` 与 `build` 全绿。
  - [x] 本地实编 `KanriDesktop-Setup-0.1.0-rc.19-amd64.exe` 并验证 PE 图标/版本资源、静默安装注册表绑定、实测线上 `http://198.13.52.209:5173` 联通与干净卸载。

---

### ISS-037 部门/跨部门空间归属与开放范围耦合导致无主空间、超管建库缺部门选择、目录树 404 分裂及离职交接失配

- **状态**：`fixed`（2026-12-16）
- **级别**：`P1`（空间归属治理与全员开放正交解耦缺失、跨部门共治与离职兜底接管断层、可见性契约 404 分裂及多端一致性缺陷）
- **影响端**：`backend`、`console`、`web`
- **发现日期**：2026-12-16
- **复现现象**：
  - 部门希望把资料空间开放给全员查阅，或需要为独立/跨部门团队（如监督部、策划部）共建空间时，原模型仅支持单 `ownerTeamId` 且无法在建库时正交配置全员访问（`all_users`）；平台超级管理员因不属于任何部门，`GET /api/v1/spaces/create-policy` 返回空 `managedTeams`，导致 Web 建库弹窗直接隐藏归属部门选择器，超管只能建出独立无部门空间，对应部门成员登录后完全看不到。
  - 部门负责人或创建人离职时：`org/teams` 移出成员未清空 `org_teams.leadAccountId` 且批量移出未提级直属下级汇报线，SCIM 离职未调用移出全部团队；`access/acl` 归属部门隐式兜底仅授予 4 项治理能力，上级接管后受不可超授校验拦截无法向新负责人转授 `edit`/`download`；离职批量资产交接误将部门空间一并转给个人，删部门也未处理名下归属/共治空间；系统缺少无主空间（`orphan`）与治理预警（`warning`）实时健康巡检。
  - `library/spaces` 仅在 `ListSpaces` 中合并了 `ManagedTeamIDs`（含 `manager` 职级），而 `ListTree`、搜索、标签、动态、链接补全、用量与导入 7 处下游接口仅按 `acl.AccessibleSpaceIDs` 过滤，导致部门负责人/管理员看得到空间却点击报 `404`。
  - Console `/teams` 的「ACL 空间授权」页签忽略后端水合的 `spaceName` 直接渲染裸 `spaceId` UUID 与英文原子能力；`/spaces` 渲染已离职创建人裸 UUID、操作列窄屏裁切且缺单空间移交入口；`/system` 运行时配置仅显示原始英文键且页签裁切；`/rbac` 缺少 `admin.ai.*` 与 `admin.identity.*` 4 项权限本地化标签；Web 左侧栏 `空间权限` 盾牌图标与底部「最近访问」截断、`SpaceSettingsPage` 缺归属部门编辑、`AclDrawer` 缺 RBAC 角色主语。
- **修复摘要**：
  - **后端底座与动态策略升级**：在 `contracts/infra/content/team_cleanup.go` 扩展 `PurgeTeamWithParent`；在 `org/teams` 新增 `clearLeadAndPromoteReportsOnRemoveAll`（默认 `true`）、移出成员清空 `leadAccountId`、批量离职同步清理主管并提级汇报线、过滤失效 `leadAccountId`、拆分 `ResolveAccountOwnedTeamIDs`（仅 `owner`+子孙）与 `ResolveTeamStewards`，并在 `federation` SCIM 离职联动移除全部团队成员。
  - **ACL 与空间双轴正交治理**：在 `access/acl` 新增 `ownerTeamImplicitRoleScope`（默认 `owner_only`）、`ownerTeamImplicitCapabilitiesMode`（默认 `full_manager` 保障离职接管完整再授权）与 `autoSyncDepartmentRulesOnOwnerTeamChange`（默认 `add_new`），支持多共治部门兜底、`InitSpaceGovernanceRules`（原子播种主归属+共治部门+全员 `all_users`+协作部门规则并修复 `memberPreset="none"` 误跳过 `owner_only` 规则）、`SyncSpaceStewardRules`、零 N+1 `BatchSpaceGovernanceSummary` 与 `RevokeDirectRulesForAccountWithReport`（返回 `unmanagedSpaceIds`）。在 `library/spaces` 新增 `coOwnerTeamIds` 持久化与双索引、3 项热配（`allowCrossDepartmentSpaces`、`onOwnerTeamDeleted` 默认 `detach_to_parent`、`defaultPublicAccessPreset`）、`domains.spaces.team-cleanup` 删部门处置钩子、`GET /api/v1/admin/spaces/governance-summary` 与服务端 `ownership`/`health`/`status` 筛选、全量统一 10 处 `accessibleSpaceIDs` 消除 404 分裂、超管 `create-policy` 返回全量部门、单空间移交活跃账号校验及按 `scope=independent_only|all` 分级离职移交。
  - **Console 与 Web 全量齐平**：升级 Console `/spaces`（健康预警横幅、归属/健康筛选、3 模式正交建库/编辑、单空间移交、防裁切操作列、`SpaceAccessDrawer` 共治横幅与全员快捷开关）、`/teams`（渲染 `spaceName` 与本地化能力、展示归属与共治空间、删部门影响面含关联空间）、`/users`（区分独立/部门空间与唯一负责部门、默认仅移交独立空间、无主预警横幅）、`/system`（运行时配置本地化标题/说明/枚举与页签换行）及 `/rbac`（补齐 `admin.ai.*`/`admin.identity.*` 5 语种标签与分组）；升级 Web `SpaceSwitcher`（超管可选单/跨部门共治 + 全员访问档位、修复盾牌图标裁切）、`SpaceSettingsPage`（归属部门与治理健康管理）、`AclDrawer`（归属横幅、`role` 角色主语与广域拒绝预警）、`Sidebar`（修复底部截断）与 `TreePanel`（错误重试提示）。
- **验收标准**：
  - [x] `org/teams`、`access/acl`、`library/spaces`、`identity/federation` 全量 Go 单测与新增跨部门共治/健康态/删部门上移/离职提级测试全绿。
  - [x] `extcatalog generate/check/openapi`、`arch-static`、`surface-check`（568 路由 / 43 配置单元 / 151 模型）、`vet`、`doccheck` 全绿。
  - [x] Console `api:check`、`lint`、`test:i18n`（2,595 键×5 语种 100%）、32 套件 93 项 Playwright 浏览器单测与 `build` 全绿；Web `api:check`、`site-config:check`、`lint`、`test:i18n`（1,450 键×5 语种 100%）、43 套件 175 项 Vitest 单测与 `build` 全绿。

---

### ISS-036 空间列表裸露创建人 UUID、子部门职级继承失真、RBAC 计数失实、显式拒绝陷阱及后台布局遮挡

- **状态**：`fixed`（2026-12-16）
- **级别**：`P1`（多部门共治核心权限语义断层、归属零信任护栏缺失、数据计数失真与多处高可见 UI/UX 缺陷）
- **影响端**：`backend`、`console`、`web`
- **发现日期**：2026-12-16
- **复现现象**：
  - 真实线上巡检发现 Console `/spaces` 列表「创建人」列直接显示裸账号 UUID（`01a2614b-...`）且右列在窄屏被裁切；部门归属空间无法由部门所有者在工作区自主创建，亦未纳入 `ListSpaces` 隐式可见集合，且 `ownerTeamId` 缺少非管理员零信任归属校验。
  - `access/acl` 在递归计算祖先团队成员职级时将子部门 `owner` / `manager` 强行降级为祖先节点的 `member`，导致对父部门（「职能部」「业务部」）配置 `owner_only` + `includeSubteams=true` 无法命中下属子部门所有者，多部门共治空间配置极难成立；同时缺少纯 Allow「仅在线查看」预设，管理员给全员或部门套用含显式拒绝（`Deny: [download, ...]`）的 `online_viewer` 时因显式拒绝优先反而误杀管理员与共治所有者。
  - `rbac.ListRoles` 与 `ListRoleAssignments` 仅统计 `rbac_role_assignments`，遗漏 `user_auths.roles` 中的基线角色（如 `user` 与直赋 `super_admin`），导致角色卡片显示「0 名用户」与实际员工归属矛盾。
  - Console 顶栏透明吸顶与页面滚动内容重叠、`<AccessModelBanner />` 第 3 张卡片右侧裁切且默认占高过多、`/acl` 有效期选择器缺少标签、选中空间根目录时左侧节点策略区呈死灰占位、URL 深链不随切换更新，且缺少类似 OpenCloud 的空间行内「成员与权限」一站式抽屉。
- **修复摘要**：
  - **后端单真源与零信任底座**：在 `accounts` 新增 `BatchActiveAccountIDsByRoles`/`ListActiveByRole`，在 `rbac` 对账合并活跃 `rbac_role_assignments` 与 `user_auths.roles` 基线角色；在 `access/acl` 新增纯 Allow `viewer` 预设（共 8 套内置预设）及 3 项热配参数（`subteamRoleInheritanceMode` 默认 `preserve_member_role`、`autoProvisionDepartmentSpaceRules`、`defaultDepartmentMemberPreset`），统一子部门职级向上继承语义并支持新建部门空间自动播种本部门成员 ACL；在 `library/spaces` 新增 `allowTeamOwnersCreateSpaces` 热配开关、`GET /api/v1/spaces/create-policy`、零信任 `canAssignOwnerTeam` 校验（`403 spaces.owner_team_forbidden`）、`ListSpaces` 隐式合并 `ownerTeamId ∈ ManagedTeamIDs` 以及零 N+1 批量水合 `ownerTeamName`/`ownerAccountName`/`ownerAccountUsername`。
  - **Console OpenCloud 风格体验与全量 UI 修复**：在 `/spaces` 新增一站式 `SpaceAccessDrawer`（归属横幅、默认 `viewer` 快捷授权、团队作用域实时预览、广域显式拒绝冲突预警条、折叠高级项与内嵌 5 秒 Explain 权限诊断器）及水合创建人/归属部门列；修复顶栏实色毛玻璃背景、`<AccessModelBanner />` 防溢截紧凑单行默认态、`/acl` URL 双向同步/根目录治理摘要卡/有效期显式标签/冲突预警，并统一三端五语种权限术语。
  - **Web 工作区齐平**：接入 `GET /api/v1/spaces/create-policy`，部门所有者可在工作区自主新建独立或所管辖部门空间并选择本部门初始成员预设；`AclDrawer` 默认选中 `viewer` 并提供同款广域显式拒绝冲突警示条。
- **验收标准**：
  - [x] `accounts`/`rbac`/`org/teams`/`acl`/`spaces` 全量单测（含新增对账、子部门继承、`viewer` 预设、部门自动播种、隐式可见、零信任 `ownerTeamId` 护栏与 DTO 水合测试）全绿。
  - [x] `extcatalog generate`/`openapi`、`arch-static`、`surface-check`（567 路由）、`vet`、`doccheck` 全绿。
  - [x] Console `api:check`、`lint`、`test:i18n`（2,526 键×5 语种 100%）、Playwright 浏览器单测与 `build`，以及 Web `api:check`、Vitest 单元/语种对账测试与 `build` 全绿。

---

### ISS-035 ACL 全员授权契约错位（422）、超管诊断失真、权限提权自锁及三平面治理断层

- **状态**：`fixed`（2026-12-16）
- **级别**：`P0`（核心授权契约失败、资源权限提权/自锁安全漏洞及三平面治理断层）
- **影响端**：`backend`、`console`、`web`
- **发现日期**：2026-12-16
- **复现现象**：
  - Console `/acl` 与 Web `AclDrawer` 在添加「所有已登录员工」规则时均发送 `principalKind: "authenticated"`，后端 `access/acl` 仅认 `"all_users"` 导致直接报错 `422 acl.invalid_input`。
  - `acl` `explainTarget` 将 `SuperAdmin` 写死为 `subjectID == p.AccountID && h.isPlatformAdmin(...)`，导致管理员诊断其他超管的文件权限时永远误判为非超管。
  - 持有 `manage_acl` 的非超管可凭空授予自己未持有的能力（如 `download`/`delete`）、可删除空间最后一条 `manage_acl` 规则导致自锁，或撤销/拒绝空间所有者与上级的权限。
  - `org_teams.deniedRbacPermissions`（Org SCP 安全天花板）未在 `access/acl` 生效；ACL 规则无法按 RBAC 角色授权、无法对团队规则限定管理职级或关闭子部门继承、列表默认裸露主体 UUID、无 `access.acl` 动态配置与过期规则自动清理，且控制台导航与文案割裂。
- **修复摘要**：
  - 统一规范 `principalKind` 为 `all_users`（后端同时兼容归一化旧值 `"authenticated"`），全量修复 Console 与 Web 契约及 i18n；在 `rbac.path@1` 新增 `AllowedAccountPermission` 修复跨主体超管 Explain 失真。
  - 在 `domains/access/acl` 新增 `access.acl` 10 项动态运行期配置、基于 `gobwas/glob` 的 Org SCP 天花板硬拦截（`acl:<cap>` / `acl:*` 并输出 `blockedByOrgCeilings`）、`PrincipalRole`（联动 `rbac.role-hooks@1` 实现改名重写/删角清理与影响评估）、团队规则 `teamRoleScope` + `includeSubteams`、部门归属空间负责人兜底治理、不可超授/反自锁/上下级保护守卫、零 N+1 主体与空间名水合、`SpaceACLEpoch` 融合 `rbacEpoch` 及 `acl.expired-rules-cleanup` 后台作业。
  - 重构控制台导航顺序与三平面导览条（`<AccessModelBanner />`），升级 `/acl`、`/teams`（SCP 快捷红线）、`/rbac`（角色关联空间 ACL 页签与删前影响提示）、`/users`（内嵌 L3 空间 ACL 模拟器）及 Web `AclDrawer`，并完成三端五语种对齐。
- **验收标准**：
  - [x] `acl` 引擎/存储单测、`rbac`/`teams`/`spaces`/`catalog` 回归、`arch-static`、`surface-check`（566 路由）、`vet`、`doccheck` 全绿。
  - [x] Console `lint`、`test:i18n`（2,494 键×5 语种）、Playwright 浏览器单测与 `build` 及 Web `api:check` 与 `build` 全绿。

---

### ISS-034 SSO 登录清空团队成员、部门职级越权、RBAC 更新字段错位及组织删除遗留孤儿权限

- **状态**：`fixed`（2026-12-16）
- **级别**：`P0`（身份同步数据破坏与权限治理安全漏洞）
- **影响端**：`backend`、`console`
- **发现日期**：2026-12-16
- **复现现象**：
  - `federation` 在每次 OIDC/SAML/LDAP 登录成功时调用 `SyncExternalMembers(ctx, tid, []string{acc.AccountID}, ...)`，导致同部门/同项目组其他已存在成员被静默清空，且传入非法节点类型 `kind: "team"`。
  - `org/teams` 成员变更接口缺少职级支配校验，团队 `manager` 可将自己或他人提权为 `owner` 甚至移除 `owner`，而上级部门 `owner` 无法管理下级子部门。
  - `rbac.UpdateRole` 更新了不存在的字段 `"category"`/`"color"`/`"description"`（实际 `ds` 标签为 `"roleType"`/`"roleColor"`/`"roleDescription"`），导致分类、颜色与说明修改静默失效；角色改名未同步 `user_auths.roles` 镜像。
  - 删除部门后未清理引用该部门的 `acl_rules` 与 `rbac_team_role_bindings`；Console `/teams` 详情头部将 `organization` 误标为 `group`，既有成员直接显示原始 UUID 且仅支持按账号 ID/角色检索。
- **修复摘要**：
  - 新增增量幂等方法 `EnsureExternalMember` 与 SCIM 汇报线同步 `SyncReportingManager`，修复 `federation` 登录同步同组成员清空缺陷及 `kind: "group"` 枚举错误。
  - 在 `org/teams` 落地严格职级支配（`owner > manager > member`）、自上而下祖先管理继承、最后 Owner 保护、部门负责人与 `org_reporting_lines` 汇报线 DAG、Org SCP 权限天花板以及被动 `teams.cleanup@1` 级联清理与删前影响评估（`delete-impact`），并在 `acl` 与 `rbac` 接入清理钩子与 `rbac.team-guard@1` 防提权护栏。
  - 修复 `rbac.UpdateRole` 持久化字段标签与角色改名跨集合同步，构建基于 `gobwas/glob` 的统一 RBAC 评估引擎（团队角色绑定、角色继承 DAG、四类作用域、Org SCP 显式拒绝优先、SoD 互斥校验、过期清理后台作业与 RBAC Explain 溯源诊断），并全量升级 Console `/teams`、`/rbac`、`/users` 交互与五语词库。
- **验收标准**：
  - [x] `TestSSOLoginPreservesPeerMembersAndUsesValidKind` 锁定连续 SSO 登录保留同组成员及 `kind: "group"`。
  - [x] `org/teams`、`identity/rbac`、`access/acl`、`identity/profiles`、`library/approvals` 全部负向单测、`arch-static`、`surface-check`、`vet` 与 Console 90 项浏览器测试全绿。

---

### ISS-033 Word/Office 预览返回 500 及每次访问实时重算导致服务器卡顿

- **状态**：`fixed`（2026-12-14）
- **级别**：`P0`（核心 Office 文档预览失败与服务端算力热点瓶颈）
- **影响端**：`backend`、`web`、`console`、`deploy`
- **发现日期**：2026-12-14
- **复现现象**：
  - 打开 8.8 MiB 含图文的 `.docx` 文件时，「原格式」与「PDF」视图均返回 HTTP 500；后端恢复日志缺少 panic 类型与代码位置。
  - 已转换的 Office/PDF 文档在每次打开、翻页、缩放与表格检索时仍反复触发服务端拆页、3 次顺序全量 PDF 水印重写、重复解析整本 Excel 与实时光栅化，造成服务端 CPU 飙升与浏览卡顿。
- **修复摘要**：
  - **消除 HTTP 500 与升级纯 Go 转换引擎**：将 `webpolicy/internal/recover` 改为标准库 `recover()` 并输出 `method`/`panicType`/`panicSite`（零敏感信息泄漏）；以 MIT 协议 `signintech/gopdf` 替换已归档的 `go-pdf/fpdf`（支持 JPEG 直通、48 MiB 图片预算、WebP/GIF/BMP/TIFF 解码、`w:txbxContent`/`w:sdtContent` 嵌套文本框与非 BMP 字符安全替代），并为转换/水印/表格/光栅化入口增加 panic 隔离；为 `blobs` 与 `spaces` 新增独立 `rawStreamUrl` 原始流令牌，彻底切断「原格式」视图误触服务端 PDF 转换的路径；修复 `outboundhttp.DoWithPolicy` 对显式请求超时的 10s 硬截断。
  - **多级缓存、Range 流式交付与分级水印架构**：在 `preview/renderer` 接入 `hotcache` L1 缓存与并发合并（`preview.sheets`/`preview.meta`/`preview.pages`/`preview.raster`/`preview.render`）及 CAS L2 持久化缓存（gzip 表格快照、幻灯片元数据、无水印基础光栅页），修复 `ErrDuplicateJob` 误退化同步渲染；新增 `GET .../preview/document` 线性化 PDF HTTP `206` Range + `ETag`/`304` 零 CPU 交付端点与 `watermarkDeliveryMode`（默认 `tiered`：可下载常规预览走 Range PDF + `MutationObserver` 自愈 `<WatermarkShield>`，仅预览/高密级/下载保持 fail-closed 服务端烧录）；将 PDF 水印合并为单次读-改-写并缓存 CJK 字体解析与水印图块；Gotenberg v8/v9 支持内嵌图降采样并在默认 Docker Compose / Helm 中预热启用。
  - **前端与控制台联动**：`PdfCanvasViewer` 与 `PresentationSlideViewer` 支持 Range 整本共享文档并解耦缩放与网络请求（缩放零重复拉取、缩略图 `IntersectionObserver` 懒加载）；`DocxNativeViewer` 接入 `rawStreamUrl` 与结构化错误解析；Console 新增水印交付模式、Gotenberg 图像质量/DPI 配置及 L1 缓存/线性化/快照/光栅页诊断指标，5 语种齐平。
- **验收标准**：
  - [x] 含 Emoji/CJK/多图/文本框的 `.docx` 转换与 `rawStreamUrl` 原始流零 500 崩溃；recover 日志输出 `panicType`/`panicSite` 且不泄漏敏感参数。
  - [x] `singleflight` 合并、重复任务去重、表格快照缓存、基础光栅页缓存及 `tiered` fail-closed 负向对照单测全绿。
  - [x] Web `OfficeSuiteViewers`（Range 交付、缩放零重拉、`<WatermarkShield>` 篡改自愈）、Console、OpenAPI 契约锁与文档门禁全通过。

---

### ISS-032 大文件上传超时与上游策略报错失真、图片预览无中文字体及多后缀预览缺失

- **状态**：`fixed`（2026-12-14）
- **级别**：`P0`（大文件上传与核心图片/多格式文件预览阻断）
- **影响端**：`backend`、`web`、`deploy`
- **发现日期**：2026-12-14
- **复现现象**：
  - 上传大文件（如 166 MiB `download.zip`）时，在分片中继或 `POST /api/v1/storage/uploads/{uploadId}/complete` 阶段失败，队列仅展示笼统的「文件存储服务暂时不可用」，无法区分超时、上游对象存储大小/权限/容量限制或分片策略错误，且后端缺少结构化排查日志。
  - 上传 `image/png` 等图片后在线预览区域仅展示「预览内容加载失败」，无具体原因与下载兜底；分享页、历史版本预览页及其他常见后缀文件（TIFF、SVG、GIF/BMP、ZIP、专业格式 `.heic`/`.psd`/`.raw`、超大文本等）存在预览能力缺失或 MIME 被前端写死为 `application/octet-stream` 污染。
- **修复摘要**：
  - **大文件流式传输、超时与 O(1) 提交重构**：验证并锁定 `httpsnoop` 与中间件链对 `http.ResponseController` 的 `Unwrap()` 保留；在 `storage.quotas` 新增可热配的 `uploadTimeoutSeconds`（默认 600 秒，范围 30–3600），将 `POST /api/v1/storage/uploads/{uploadId}/complete` 标记为 `Streaming: true` 并在全部上传/流式路由动态应用超时截止时间；移除 `s3driver` 整包 `http.Client.Timeout` 改用 `ResponseHeaderTimeout: 180s`、修复 `GetObject` 并发闸门提前释放并规范化 `CompleteMultipart` ETag 引号；在 `contracts/infra/objectstore` 扩展 `Mover` 契约与 `ObjectInfo.SHA256`，`localdriver` 实现未加密对象 O(1) 原子重命名与已知摘要免二次全盘扫盘；`StatBlobs` 与 `CreateUploadSession` 补齐物理 `HeadObject` 核验以自愈幽灵秒传记录。
  - **上游存储策略错误分类与端到端诊断**：在 `contracts/infra/objectstore` 新增 `StorageError` 及细粒度哨兵错误（`ErrEntityTooLarge`/`ErrEntityTooSmall`/`ErrAccessDenied`/`ErrStorageFull`/`ErrMultipartInvalid`/`ErrTimeout`/`ErrThrottled`），`observedBlobStore` 对 4xx 上游策略拒绝不计入熔断器故障；`s3driver`/`localdriver` 与 `blobs` 路由将其映射为精确 HTTP 状态码、5 语种人类可读提示及结构化 `slog` 日志（含驱动、操作、上游状态码、错误码与请求 ID）；Web 端 `uploadManager` / `UploadQueuePanel` 解析后端 JSON 与 S3 XML 错误体，多行完整展示真实失败原因并记录控制台诊断日志。
  - **Alpine CJK 字体、MIME 污染修复与多后缀预览齐平**：后端全部容器镜像预装 Apache-2.0 `font-droid-nonlatin` 字体，纯 Go 字体引擎新增 `.ttc` Face-0 SFNT 抽取与递归目录扫描，并向下暴露 `docpreview.ErrFontUnavailable`；预览闸口对历史 `application/octet-stream` 记录按后缀动态修正内联 MIME、对内联 SVG 施加沙箱 CSP、支持 GIF/BMP/TIFF 解码及 TIFF→PNG 在线转码，并在工作区遵循管理员 `failClosedOnWatermarkError` 策略（分享端继续严格 fail-closed）；Web 端消除上传 `application/octet-stream` 污染，为 `ImageLightbox` 与音视频播放器补齐 HTTP/解码失败诊断与下载兜底，在 `ShareLandingPage` 与 `VersionPreviewModal` 接入 `ZipPreviewViewer`，为 `.heic`/`.psd`/`.raw` 与超 4 MiB 纯文本补齐友好引导与下载入口。
- **验收标准**：
  - [x] `http.ResponseController` 超时续期经中间件回归测试锁定；`uploadTimeoutSeconds` 可热配且 `complete` 路由支持长流式提交；`s3driver` 无整包超时误杀且 `localdriver` 支持 O(1) 原子提交。
  - [x] 上游存储 413/403/507/400/504/429 策略与基础设施错误具备端到端清晰中文/五语文案、后端结构化 `slog` 日志及熔断器 4xx 隔离。
  - [x] `StatBlobs` / `CreateUploadSession` 遇物理缺失自动自愈幽灵秒传记录；Alpine 容器内嵌 CJK 字体并支持 `.ttc` 抽取，水印图片预览恢复正常。
  - [x] 修复 MIME 污染、补齐 TIFF/SVG/GIF/BMP/ZIP/音视频/大文本/专业格式预览与错误诊断，并通过 Go、Web、Console、契约锁与文档门禁。

---

### ISS-031 S3 对象存储强制浏览器跨域直传、无同源中继导致 Web 端无法上传任何文件

- **状态**：`fixed`（2026-12-11）
- **级别**：`P0`（S3 存储下核心上传功能完全阻断）
- **影响端**：`backend`、`web`、`console`
- **发现日期**：2026-12-11
- **复现现象**：
  - 在 Console 存储拓扑中配置 S3 兼容对象存储（实测 RustFS `http://nat1.materiallib.com:9000`，探活显示「就绪」），Web 端通过「新建文档」创建/编辑 Markdown 文档正常（服务端直连 S3 `PutObject`），但通过「上传文件 / 上传文件夹 / 拖拽上传」上传任意文件（如 `127 B` 的 `credentials.json`）均失败，队列报错 `Failed to fetch`，浏览器控制台报跨域预检拦截 `No 'Access-Control-Allow-Origin' header is present on the requested resource`。
- **修复摘要**：
  - **底层对象存储契约与 S3/本地驱动升级**：在 `contracts/infra/objectstore` 扩展可选 `PartUploader` 与 `UploadModeProvider` 契约；`s3driver` 与 `localdriver` 落地服务端 `UploadPart`；`s3driver` 引入 4 MiB 内存封顶、超限自动落临时文件并清理的 `ensureSeekableBody`（同时 `observedBlobStore` 保留 `io.ReadSeeker`），确保纯 HTTP/HTTPS 兼容 S3 的 SigV4 负载签名稳定可靠；修复 `s3driver.CopyObject` 中 `CopySource` 保留 `/` 路径分段编码；将 `publicBaseUrl` 接线为独立预签名端点并在 `S3DriverFactory.Meta()` 暴露每池 `uploadMode` 枚举（`inherit` / `proxy` / `auto` / `direct`）。
  - **驱动无关同源上传中继与动态策略**：在 `storage.quotas` 运行时配置新增热更新枚举 `uploadTransportMode`（默认 `proxy`，可选 `auto` / `direct`）；在 `domains/storage/blobs` 新增 `relay1.` HMAC 签名中继令牌与会话级 `storeId` 池绑定，升级 `PUT /api/v1/storage/direct/{token}` 支持任意远端对象存储的单文件与分片同源流式中继（含 `MaxBytes` 413 严格限额与长连接超时续期），`auto` 模式同步下发同源 `fallbackGrant`。
  - **Web 自动回退与 Console 配置引导**：`web/src/lib/api/storage.ts` 实现大小写无关请求头去重（防 SigV4 重复 `Content-Type`）、`auto` 模式 CORS/网络失败或缺失 `ETag` 响应头时自动无缝回退 `fallbackGrant` 并记忆受阻源、JSON `etag` 回退读取以及严格 `direct` 模式下的本地化可行动诊断提示；Console 存储表单与 5 套前后端语言包同步补齐上传传输模式文案。
- **验收标准**：
  - [x] 在 `contracts/infra/objectstore` 扩展可选 `PartUploader` 与 `UploadModeProvider` 契约，在 `s3driver` / `localdriver` 落地服务端 `UploadPart`、安全可寻址请求体封装、`CopySource` 路径分段编码修复、`publicBaseUrl` 独立预签名端点及每池 `uploadMode` 覆盖。
  - [x] 在 `storage.quotas` 运行时配置新增可热更新的 `uploadTransportMode`（`proxy` 默认 / `auto` / `direct`），在 `domains/storage/blobs` 落地驱动无关 HMAC 签名中继令牌（`relay1.`）、会话绑定 `storeId` 防热切错池、`PUT /api/v1/storage/direct/{token}` 单文件/分片流式中继（含 `MaxBytes` 413 守卫与超时续期）及 `auto` 模式 `fallbackGrant` 签发。
  - [x] Web 端支持大小写无关请求头合并、`auto` 模式 CORS/网络/缺 ETag 自动无缝回退同源 `fallbackGrant`（含同源会话级记忆）、JSON `etag` 回退读取及严格 `direct` 模式下的本地化可行动诊断提示；Console 暴露全局与每池上传传输模式动态配置。
  - [x] 补齐 S3/blobs/Web 红灯负向对照单元测试并通过全量后端、前端、契约锁与文档门禁。

---

### ISS-018 Yjs 实时协同日志无压缩截断、票据仅存进程内存且绕过审批闸口

- **状态**：`fixed`（2026-12-11）
- **级别**：`P0`（数据一致性与安全边界缺陷）
- **影响端**：`backend`
- **发现日期**：2026-12-10
- **修复摘要**：
  - 集成 `github.com/reearth/ygo` 在历史更新裁剪前将旧增量合并压缩为完整 Yjs CRDT 状态基线；发送缓冲区溢出时主动关闭慢客户端触发重同步，避免静默丢帧分叉。
  - 协同票据改存分布式缓存并保留单机回退；移除 `InsecureSkipVerify: true` 并校验可信 WebSocket Origin；接入 `ArchiveIntervalSeconds` 定时自动归档任务；在启用 `approvalRequired` 的目录拦截协同直发；`AcquireLock` 改为原子条件写入且 `CheckWriteAllowed` 遇存储异常保持 fail-closed。
- **验收标准**：
  - [x] 历史更新修剪前先完成 CRDT 状态快照压缩，发送缓冲区溢出主动断开慢客户端触发重同步。
  - [x] 协同票据改存分布式缓存，`ArchiveIntervalSeconds` 接入定时归档作业，并按可信源策略校验 WebSocket Origin。
  - [x] 启用 `approvalRequired` 目录拦截协同直发，`AcquireLock` 改为原子条件写入且锁校验 fail-closed。
  - [x] 补齐跨节点票据、历史压缩回放、审批拦截与并发抢锁负向测试。

---

### ISS-019 文档审批未校验指定审批人且先发布正式版本后改状态存在并发竞态

- **状态**：`fixed`（2026-12-11）
- **级别**：`P1`（权限边界与并发正确性缺陷）
- **影响端**：`backend`
- **发现日期**：2026-12-10
- **修复摘要**：
  - 修正 `canApprove()`：指定 `ReviewerAccountIDs` 非空时校验审批人名单并允许多人会签（`quorumCount`），阻断未指定主体越权审批。
  - 将 `Approve()` 升级为原子 `pending -> publishing -> approved` 状态机，先条件抢占 `publishing` 再提交正式版本，发布失败回滚状态，消除并发重复发布竞态。
- **验收标准**：
  - [x] 执行 `ReviewerAccountIDs` 鉴权规则与多人会签计数校验。
  - [x] 批准流程先原子抢占 `publishing` 中间态再发布正式版本并落终态 `approved`，失败可安全回滚。
  - [x] 新增并发双审批竞态测试与指定审批人权限矩阵测试。

---

### ISS-020 纯 Go 文档预览剥离非 ASCII 字符且 PDF 水印硬编码拉丁字体导致 CJK 失效

- **状态**：`fixed`（2026-12-11）
- **级别**：`P1`（核心预览与防泄密功能缺陷）
- **影响端**：`backend`
- **发现日期**：2026-12-10
- **修复摘要**：
  - 纯 Go PDF 生成与 `WatermarkPDF` 支持嵌入式/可配置 CJK TrueType 字体（`preview.renderer.cjkFontPath`），消除 `sanitizeASCII` 与拉丁字体限制，中/日/韩字符均正确渲染。
  - 强制水印场景下加水印失败严格 fail-closed 返回错误，不再回退无水印原流；为 `preview_artifacts` 增加可配置 TTL/LRU 后台淘汰与清扫任务。
- **验收标准**：
  - [x] 纯 Go PDF 预览与动态 PDF 水印支持 CJK 字体渲染。
  - [x] 强制水印场景加水印失败保持 fail-closed。
  - [x] 为 `preview_artifacts` 增加 TTL/LRU 清理任务与回归测试。

---

### ISS-021 全文检索丢弃正文高亮片段、存在 N+1 回表风暴及嵌入式索引跨进程锁冲突

- **状态**：`fixed`（2026-12-11）
- **级别**：`P1`（核心能力断层与性能瓶颈）
- **影响端**：`backend`、`web`
- **发现日期**：2026-12-10
- **修复摘要**：
  - `GET /api/v1/search` 透传 `snippet`、`score`、`path`（无 `preview` 权限保持片段剥离），新增 `mime`/`kind`/`updatedBy`/`updatedAfter`/`updatedBefore`/`sizeMin`/`sizeMax` 多维筛选与目录节点索引；引入 `github.com/go-ego/gse` CJK 分词器，消除热路径逐条 `GetNodeDetail` N+1 回表并修复按符文截断 UTF-8 与 `DeleteBySpace` 分批清理。
  - Web `CommandPalette` 与 `SearchPanel` 接入 TanStack Query 缓存与 `AbortSignal`、纯 React 安全高亮片段（`SearchSnippet`）、相对路径展示、类型/时间筛选器与分页。
- **验收标准**：
  - [x] `GET /api/v1/search` 透传 `snippet`、`score` 与 `path`（无 `preview` 权限继续剥离），Web 搜索面板与命令面板渲染高亮片段、多维筛选与分页。
  - [x] 消除搜索热路径 N+1 查询，修复符文安全截断、`DeleteBySpace` 分批清理与目录节点索引。
  - [x] 补充跨进程/多副本驱动提示与回归测试。

---

### ISS-022 桌面同步清单每页全扫空间且子树筛选晚于分页导致越界返回

- **状态**：`fixed`（2026-12-11）
- **级别**：`P1`（协议正确性与扩展性缺陷）
- **影响端**：`backend`
- **发现日期**：2026-12-10
- **修复摘要**：
  - 将 `cursor` 与基于 `rootNodeId` / `ancestorIds` 的子树筛选条件直接下推至数据层分页查询，消除 `O(N^2)` 全表扫描与分页后过滤错漏；批量拉取 `GetSyncChanges` 节点详情消除 N+1 查询。
- **验收标准**：
  - [x] `cursor` 与子树祖先条件下推至数据层查询，避免每页全表扫描与跨页子树越界。
  - [x] 消除 `GetSyncChanges()` 逐节点 N+1 读取并补充跨页子树同步回归测试。

---

### ISS-023 Console 员工详情页 PAT、团队与活跃会话存在三处实态 DTO 契约漂移

- **状态**：`fixed`（2026-12-11）
- **级别**：`P1`（核心治理功能阻断）
- **影响端**：`console`
- **发现日期**：2026-12-10
- **修复摘要**：
  - 建立全量 OpenAPI 3.1 → TypeScript 自动生成管线（`pnpm run api:generate` / `api:check`），并在 [admin-api.ts](../../../console/src/lib/admin-api.ts) 中对齐 PAT（`id`/`tokenPrefix`）、团队（`{ team, role }` 解包）、活跃会话（`maskedIp`/`lastSeenAt`）与重置密码（`sessionsRevoked`）响应契约。
- **验收标准**：
  - [x] 对齐员工详情页会话、PAT、团队与重置密码响应契约并接入全量 OpenAPI TypeScript 契约生成。
  - [x] 控制台 `api:check` 与浏览器单元测试全绿通过。

---

### ISS-024 Console 提权 Bearer 过期触发整站登出、非管理员无权兜底放行且缺失 ACL 二次验证入口

- **状态**：`fixed`（2026-12-11）
- **级别**：`P1`（鉴权体验与权限门禁缺陷）
- **影响端**：`console`
- **发现日期**：2026-12-10
- **修复摘要**：
  - 为 `KanriAdminError` 标记 `usedBearerToken`，在 `query-client.ts` 与 `main.tsx` 注册独立 `registerBearer401Handler`，提权 Bearer `401` 仅清除 Sudo 会话并提示重新解锁，不再触发整站登出；`secrets-panel.tsx` 在 Sudo 锁定时立即隐藏已揭示明文。
  - 移除 `sidebar-data.ts` 中 `permissions.length === 0` 兜底放行；在 `/acl` 接入 `/api/v1/security/step-up/*` 二次验证弹窗、展示继承生效的 `effective` 策略，并修复规则到期时间本地时区格式化。
- **验收标准**：
  - [x] 区分普通会话 `401` 与提权 Bearer `401`，锁定 Sudo 立即清空已揭示密钥显示。
  - [x] 移除 `permissions.length === 0` 侧栏放行兜底。
  - [x] Console `/acl` 集成 Step-Up 弹窗、展示继承生效策略并修复到期时间时区转换。

---

### ISS-025 Web 单片续传提交旧会话 ID、超百条目录上传冲突失灵且登出未清理上传队列

- **状态**：`fixed`（2026-12-11）
- **级别**：`P1`（上传可靠性与多账号隔离缺陷）
- **影响端**：`web`
- **发现日期**：2026-12-10
- **修复摘要**：
  - 修复 `web/src/lib/api/storage.ts` 单片续传重建会话后未更新 `activeUploadId` 的问题；在 `uploadManager.ts` 新增按页遍历 `hasMore` 的 `findChildNodeByName` 消除 100 条目录截断；登出时清空 `useUploadQueueStore` 与 `queryClient`；未登录态切换主题跳过远端 `patchMySettings`。
- **验收标准**：
  - [x] 单片续传重建会话后同步更新 `activeUploadId`。
  - [x] 目录上传与覆盖查找支持完整分页遍历。
  - [x] 登出清空上传队列且未登录态不发远端主题 PATCH，已补充单元测试（`e3-fixes.test.tsx`）。

---

### ISS-026 Web 编辑器双链自动补全数据源恒为空且自动保存开关未接落盘逻辑

- **状态**：`fixed`（2026-12-11）
- **级别**：`P2`（核心编辑体验缺陷）
- **影响端**：`web`
- **发现日期**：2026-12-10
- **修复摘要**：
  - 在 `web/src/stores/tree.ts` 实时维护 `flatPages` 索引供 `[...]` 与 `[[...]]` 双链补全；新增 IndexedDB（含 `localStorage` 回退）本地草稿持久化模块（`draftStorage.ts`）并在 `DocumentView` 实现 1s 防抖自动落盘与恢复/丢弃横幅；修复 `insertHeadingAtStart` 重复叠加 `#` 与光标偏移。
- **验收标准**：
  - [x] 填充 `flatPages` 数据源恢复双链补全。
  - [x] 实现本地草稿自动保存/恢复并修复标题命令，已通过 `e3-fixes.test.tsx` 验证。

---

### ISS-027 Web 窄屏目录大纲消失、可下载水印文档被打印样式隐藏且多处交互缺少无障碍语义

- **状态**：`fixed`（2026-12-11）
- **级别**：`P2`（响应式、打印与无障碍体验缺陷）
- **影响端**：`web`
- **发现日期**：2026-12-10
- **修复摘要**：
  - 在 `DocumentView` 为 `<1280px` 视口补齐 `TocDropdownButton`（`xl:hidden`）目录大纲入口；将 `@media print` 隐藏条件收窄至 `data-print-protected="true"`（仅 `disableDownload === true` 时阻止打印，允许可下载水印文档正常打印）；将 `SharedTextPreview` 请求凭据改为 `credentials: 'include'`。
- **验收标准**：
  - [x] `<1280px` 视口提供下拉大纲入口；可下载水印文档可正常打印。
  - [x] 分享文本预览使用 `credentials: 'include'`，相关单元测试全部通过。

---

### ISS-028 Console 多处列表与下拉硬编码百条截断、错误静默呈空且高危操作缺确认

- **状态**：`fixed`（2026-12-11）
- **级别**：`P2`（大组织可用性与防误操作缺陷）
- **影响端**：`console`
- **发现日期**：2026-12-10
- **修复摘要**：
  - 基础设施工单重配对话框补齐 PostgreSQL 选项与 DSN 配置；同步终端平台筛选补齐 `iOS` / `Android` 并显式区分错误态与空态；RBAC 权限分组与 5 语种补齐 `admin.dlp.*`、`admin.search.*`、`admin.webhooks.*`、`admin.teams.read` 等缺失权限标签；后台任务表补齐取消/重试动作，维护面板补齐协调备份与校验确认。
- **验收标准**：
  - [x] 补齐基础设施工单 PostgreSQL 选项、同步终端移动平台筛选、缺失 RBAC 权限标签与错误态展示。
  - [x] 控制台 `lint`、`test:i18n`、61 项浏览器测试与 `build` 全部通过。

---

### ISS-029 CI 缺少 PR 门禁与前端静态检查、发布未产出签名更新源且容器指标仅回环监听

- **状态**：`fixed`（2026-12-11）
- **级别**：`P2`（工程质量门禁与生产可观测缺陷）
- **影响端**：`backend`、`console`、`web`、`deploy`
- **发现日期**：2026-12-10
- **修复摘要**：
  - `.github/workflows/backend.yml` 补齐 `pull_request` 门禁与 `frontend` 作业（覆盖 `web` 与 `console` 的 `api:check`、`site-config:check`、`lint`、`test`、`build`）；`.github/workflows/release.yml` 在打包阶段接入 `localrelease -audit -target all` 及配置签名密钥后的 `localrelease -publish-feed` 签名 Update Feed v1 产出；后端 `/metrics` 支持经 `system.observability` 配置的内网 CIDR 白名单或 Bearer 令牌在容器网络暴露。
- **验收标准**：
  - [x] `pull_request` CI 流水线覆盖后端与双端前端全量校验。
  - [x] 发布流水线启用 `localrelease -audit` 并支持条件生成签名 `Update Feed v1`。
  - [x] `/metrics` 支持显式内网白名单或 Bearer 鉴权暴露并附带单测验证。

---

### ISS-030 对象存储缺少位置归属、头像脱离拓扑声明且实时网关缓存路由过早求值失效

- **状态**：`fixed`（2026-12-11）
- **级别**：`P1`（多存储切换数据可达性与跨副本实时连接缺陷）
- **影响端**：`backend`
- **发现日期**：2026-12-11
- **修复摘要**：
  - `domains/storage/blobs` 新增 `blob_placements` 位置账本、`store_inventory_snapshots` 与 `blob_mobility_leases`，上传预检与复活校验目标池物理存在性，预览/下载令牌支持可选 0-RTT `storeId` 定位提示（`api.HintedGrants`）。
  - `domains/identity/profiles` 在 `Descriptor().Needs` 中补齐 `storage.KindBlob` 声明并纳入容量盘点与流转范围。
  - `domains/realtime/gateway` 改为运行期延迟解析缓存路由，明确区分 `memory` 无远程缓存模式（返回 `nil` 保留本地 `hotcache`）与分布式 Redis 模式，补充双模式回归测试。
- **验收标准**：
  - [x] 对象位置账本（`blob_placements`）落地，多池并存与切换时按物理位置读取并在去重秒传前校验物理存在性。
  - [x] `domains.profiles` 补齐 `KindBlob` 声明。
  - [x] `realtime/gateway` 延迟解析缓存路由且单机 `memory` 与分布式模式双测试通过。

---

### ISS-001 Web 端分享链接无法生成（前后端枚举契约不一致）

- **状态**：`fixed`（2026-12-07）
- **级别**：`P1`（核心功能阻断）
- **影响端**：`web`、`backend`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在 Web 用户端打开任意文档的「分享链接」弹窗。
  - 访问权限选择「允许在线查看与下载」，访问范围无论选择「仅登录员工可访问」还是「持链接的任何人可访问」，点击「生成链接」均失败并提示 `提交的请求参数或查询条件无效。`（HTTP 422 `spaces.invalid_input`）。
- **根因定位**：
  - 后端 [backend/extensions/domains/library/spaces/api/types.go](../../extensions/domains/library/spaces/api/types.go#L37-L41) 与校验逻辑 [backend/extensions/domains/library/spaces/internal/store/mutations.go](../../extensions/domains/library/spaces/internal/store/mutations.go#L1092-L1109) 定义的合法枚举为：
    - `mode`：`preview_only` | `preview_and_download`
    - `accessScope`：`internal` | `public`
  - Web 前端此前在 [web/src/features/shares/ShareModal.tsx](../../../web/src/features/shares/ShareModal.tsx)、[web/src/lib/api/shares.ts](../../../web/src/lib/api/shares.ts)、[web/packages/contracts-sdk/src/index.ts](../../../web/packages/contracts-sdk/src/index.ts) 与 [web/src/features/shares/ShareLandingPage.tsx](../../../web/src/features/shares/ShareLandingPage.tsx) 中使用了漂移值 `preview_download` 与 `authenticated`，同时有效分享列表直接拼接了原始英文 `{link.accessScope} · {link.viewCount ?? 0} views`。
- **修复摘要**：
  - 统一 Web 前端 `ShareMode` / `ShareAccessScope` 枚举为 `preview_only` / `preview_and_download` 与 `internal` / `public`，并在 5 语种 locale 中补齐有效分享列表的范围与浏览次数文案。
  - 新增 [web/src/features/shares/__tests__/ShareModal.test.tsx](../../../web/src/features/shares/__tests__/ShareModal.test.tsx) 覆盖全部 4 种权限与范围组合及负向断言（确保历史漂移枚举不再出现）。
- **验收标准**：
  - [x] 统一前端分享枚举为 `preview_only` / `preview_and_download` 与 `internal` / `public`，与后端 OpenAPI 契约完全对齐。
  - [x] 4 种「访问权限 × 访问范围」组合载荷与落地页下载判定均已对齐后端契约。
  - [x] 有效分享列表中的访问范围与浏览次数使用当前语言文案展示。
  - [x] 补齐 `ShareModal` 单元测试覆盖 4 种组合与负向断言。

---

### ISS-002 Console 精细权限治理中心未完全接入 i18n，大量暴露技术命名

- **状态**：`fixed`（2026-12-07）
- **级别**：`P2`（i18n 缺失 / 可用性缺陷）
- **影响端**：`console`、`backend`、`web`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在管理控制台进入「精细权限中心」（`/acl`）并选择简体中文，页面大面积出现中英混排、重复预设键（如 `online_viewer (online_viewer)`）、裸露 12 项原始能力键与裸 UUID（`user: 01a25123-...`）。
- **根因定位**：
  - [console/src/features/acl/index.tsx](../../../console/src/features/acl/index.tsx) 此前直接硬编码英文文案并渲染原始枚举字符串；后端 [backend/extensions/domains/access/acl/internal/engine/engine.go](../../extensions/domains/access/acl/internal/engine/engine.go#L259-L320) 的 `BuiltinPresets` 返回纯领域键（`Name: "online_viewer"`），前端直接拼接 `{p.name} ({p.key})`。
- **修复摘要**：
  - 新增 [console/src/lib/acl-i18n.ts](../../../console/src/lib/acl-i18n.ts)，提供 12 项原子能力、7 套内置预设、主体类型、允许/拒绝语义及用户/部门/资料空间名称反查辅助函数，并重写 [console/src/features/acl/index.tsx](../../../console/src/features/acl/index.tsx) 全部 3 个标签页与 Explain 面板。
  - 同步在 Console 5 语种 locale 与 Web [web/src/features/acl/AclDrawer.tsx](../../../web/src/features/acl/AclDrawer.tsx) 中补齐内置预设本地化展示。
- **验收标准**：
  - [x] Console 5 语种 locale 补齐精细权限中心全部静态文案、12 项原子能力名称与说明、7 套内置预设名称与说明、Allow/Deny 语义及 Explain 诊断面板文案。
  - [x] 内置权限预设下拉与卡片优先展示本地化人类可读名称（自定义预设则展示用户自定义名称），不再出现 `online_viewer (online_viewer)`。
  - [x] 已生效规则列表与 Explain 结果将 `user` / `team` 主体反查为员工姓名（邮箱）或部门名称展示，避免裸露 UUID。
  - [x] 5 语种 locale 键集完成 100% 校验对齐。

---

### ISS-003 Web 端个人访问令牌（PAT）权限分配直接展示原始作用域字符串

- **状态**：`fixed`（2026-12-07）
- **级别**：`P2`（i18n / 可读性缺陷）
- **影响端**：`web`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在 Web 用户端进入「个人与桌面同步设置 → 访问令牌 (PAT)」（`/settings`），权限勾选区域直接列出 `profile:read`、`spaces:read`、`files:preview` 等原始作用域字符串，且有效期天数输入框缺少字段标题与单位说明。
- **根因定位**：
  - 后端 `GET /api/v1/pats/scopes`（[backend/extensions/domains/identity/pats/internal/http/handler.go](../../extensions/domains/identity/pats/internal/http/handler.go#L301-L336) 与 [zh-Hans.json](../../extensions/domains/identity/pats/internal/locales/zh-Hans.json#L16-L26)）已按请求 `Accept-Language` 返回本地化 `description`，但 [web/src/features/settings/SettingsPage.tsx](../../../web/src/features/settings/SettingsPage.tsx) 此前仅渲染了原始 `sc.scope`。
- **修复摘要**：
  - 改造 [web/src/features/settings/SettingsPage.tsx](../../../web/src/features/settings/SettingsPage.tsx) 权限选择区与已签发令牌列表，展示面向普通员工的本地化标题与后端 `sc.description`（技术标识降级为辅助展示），并为令牌名称与有效期补齐 `<Label>`。
  - 5 语种 `web/src/locales/*/kanri.json` 补齐 `settings.patScopes.*` 及表单标签文案。
- **验收标准**：
  - [x] 每个 PAT 权限项展示面向普通用户的本地化名称与说明（利用后端返回的 `sc.description` 并在前端 locale 补齐简洁标题，原始 `scope` 仅作为次要辅助标识）。
  - [x] 为「令牌名称」与「有效期（天）」输入框补齐清晰的字段标签。
  - [x] 已签发令牌列表中的权限标签同步展示友好名称。

---

### ISS-004 Console 首次初始化向导密码不足 8 位时校验提示不明确

- **状态**：`fixed`（2026-12-07）
- **级别**：`P3`（表单校验与交互体验）
- **影响端**：`console`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在管理控制台首次初始化向导第 3 步「超级管理员」（`/setup`），用户填满所有字段但初始密码少于 8 位时，点击「下一步」弹出 `请先完整填写当前步骤的必填项`，导致用户误以为仍有空白字段未填。
- **根因定位**：
  - [console/src/features/setup/index.tsx](../../../console/src/features/setup/index.tsx) 中 `handleNext()` 此前未细分 Setup Token、邮箱、用户名长度（`>= 2`）与密码长度（`>= 8`）校验失败原因，密码输入框亦未展示最小长度说明。
- **修复摘要**：
  - 在 [console/src/features/setup/index.tsx](../../../console/src/features/setup/index.tsx) 为超级管理员步骤拆分精确校验错误提示，并在密码输入框补充占位文案与长度提示；同步更新 Console 5 语种 locale。
- **验收标准**：
  - [x] 密码输入框通过 placeholder 与 helper text 明确提示「至少 8 位」。
  - [x] `handleNext()` 针对邮箱格式无效、用户名少于 2 位、密码少于 8 位、两次密码不一致、缺少 Setup Token 分别给出精确的本地化错误提示。
  - [x] 5 语种 locale 同步新增对应校验提示文案。

---

### ISS-005 Console 调用 `RequireBearerOnly` 高危运维/审计接口存在鉴权断层

- **状态**：`fixed`（2026-12-07）
- **级别**：`P1`（高危运维功能阻断 / 鉴权断层）
- **影响端**：`console`、`backend`
- **提出日期**：2026-12-07
- **复现现象**：
  - 后端将系统更新写操作与合规审计日志接口保护在 `RequireBearerOnly` 门禁下，显式拒绝浏览器 Cookie 会话与 PAT；Console 此前尝试通过 `createCompliancePAT` 申请 `['admin:read', 'admin:write']` PAT，在默认部署下直接返回 `pats.invalid_scope`。
- **根因定位**：
  - `RequireBearerOnly`（[sessionguard/internal/guard/modern.go](../../extensions/platform/sessionguard/internal/guard/modern.go)）有意拒绝 Cookie 与 `kr_pat_` PAT，只接受直连主存储的会话 Bearer Token；[backend/extensions/domains/identity/pats/internal/config/config.go](../../extensions/domains/identity/pats/internal/config/config.go#L16-L28) 中 `DefaultAllowedScopes` 不含 `admin:*`。
- **修复摘要**：
  - 后端新增 `POST /api/v1/auth/elevated-bearer`（[elevated.go](../../extensions/domains/identity/accounts/internal/session/elevated.go)、[login.go](../../extensions/domains/identity/accounts/internal/http/login.go)），要求已登录会话主体重新输入当前密码（拒绝 PAT 调用，接入登录限流与 `accounts.elevated_bearer.issue` 审计），签发 15 分钟短时会话 Bearer Token 并设置 `Cache-Control: no-store`，同步更新 [http-and-auth.md](../specs/http-and-auth.md#2-authentication-modes)。
  - Console 移除失效的 `createCompliancePAT`，新增可复用高危解锁条 [elevated-bearer-bar.tsx](../../../console/src/components/elevated-bearer-bar.tsx) 并接入合规审计、系统更新与基础设施重配页面。
- **验收标准**：
  - [x] 确立并实现基于密码二次验证的管理员 15 分钟短时提权 Bearer Token 端点，保持 `RequireBearerOnly` 零降级。
  - [x] 具备对应 RBAC 权限的管理员在默认部署下可通过 Console 密码提权后调用审计、系统更新与基础设施重配接口。
  - [x] 补齐 [elevated_test.go](../../extensions/domains/identity/accounts/internal/session/elevated_test.go) 与 [output_test.go](../../extensions/domains/identity/accounts/internal/http/output_test.go) 单元及 HTTP 边界测试（含 PAT 拒绝、错误密码拒绝与无 Cookie 泄露断言）。

---

### ISS-006 Console 系统更新控制面未开放后端已实现的自定义更新源与升级/回滚能力

- **状态**：`fixed`（2026-12-07）
- **级别**：`P1`（核心运维能力未接入）
- **影响端**：`console`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在 Console「系统配置与更新 → 系统更新状态」（`/system`）中，仅展示 4 个英文只读字段，未接入后端已实现的 7 个自定义更新源、校验、检测、预下载、升级回滚与历史记录接口。
- **根因定位**：
  - 后端 [backend/extensions/domains/site/systemupdate/internal/httpapi/handler.go](../../extensions/domains/site/systemupdate/internal/httpapi/handler.go#L125-L340) 与 [service.go](../../extensions/domains/site/systemupdate/internal/control/service.go#L67-L160) 已完整提供 8 个接口，但 Console 此前仅封装了 `/status`。
- **修复摘要**：
  - 在 [console/src/lib/admin-api.ts](../../../console/src/lib/admin-api.ts) 补齐全部 7 个缺失的系统更新 API 封装与类型定义。
  - 新增 [console/src/features/system/system-update-panel.tsx](../../../console/src/features/system/system-update-panel.tsx)，接入 `ElevatedBearerBar`、3 种运行模式（`disabled` / `advisory` / `managed`）本地化说明、自定义更新源编辑与验签测试、版本检查、预下载（Stage）、带二次确认的升级/回滚以及历史操作记录表。
- **验收标准**：
  - [x] 在 `admin-api.ts` 补齐全部 7 个缺失的系统更新接口封装（接入 ISS-005 提权 Bearer 鉴权）。
  - [x] 在 `/system`「系统更新」页签开放状态模式引导、自定义更新源编辑与验证、版本检查与预下载、托管模式二次确认升级/回滚与操作历史表格。

---

### ISS-007 Console 系统配置管理未完全开放（基础设施初始化后只读、运行时配置缺表单与回滚）

- **状态**：`fixed`（2026-12-07）
- **级别**：`P2`（运维能力不完整 / 交互体验）
- **影响端**：`console`、`backend`
- **提出日期**：2026-12-07
- **复现现象**：
  - `/system` 顶部基础设施卡片初始化后永久只读；运行时配置仅裸 JSON 且缺少修订历史与回滚；功能开关无法编辑；密钥状态未展示。
- **根因定位**：
  - 后端 [setup/internal/httpapi/handler.go](../../extensions/domains/site/setup/internal/httpapi/handler.go#L155-L243) 仅限首次 Setup Mode 调用；`runtimeconfig` 的修订历史/回滚、`feature-flags` 的 `PATCH` 与 `secrets` 查询接口此前均未接入 Console。
- **修复摘要**：
  - 后端契约与系统层：扩展 [contracts/infra/setup/setup.go](../../contracts/infra/setup/setup.go) 增加 `InfrastructureConfigStore` 脱敏读/保留密钥探针/原子写契约；在 [config_file.go](../../extensions/system/config/internal/store/config_file.go) 实现脱敏读取、空密钥继承与环境变量覆盖检测；新增独立运行态单元 `domains.setup.admin-http`（[admin_handler.go](../../extensions/domains/site/setup/internal/httpapi/admin_handler.go)）暴露脱敏读取、三项连通性测试及强制全探针校验的 `PUT /api/v1/admin/system/infrastructure`（含审计事件，不进入 Setup Mode）。
  - Console 控制台：新增 [runtime-config-panel.tsx](../../../console/src/features/system/runtime-config-panel.tsx)（Schema 驱动表单 + JSON 视图切换 + 修订历史与回滚）、[secrets-panel.tsx](../../../console/src/features/system/secrets-panel.tsx)（脱敏巡检与按需显隐）、[infra-reconfig-dialog.tsx](../../../console/src/features/system/infra-reconfig-dialog.tsx)（数据库/缓存/S3 受控重配、探针验证、环境变量覆盖与不自动迁移提示、重启生效提示），并在 [system/index.tsx](../../../console/src/features/system/index.tsx) 增加功能开关在线编辑弹窗与 5 语种 i18n。
- **验收标准**：
  - [x] 「运行时配置」页签基于后端 `schemas` 渲染结构化表单（保留 JSON 高级视图切换），并接入修订历史列表与一键回滚。
  - [x] 「功能开关」支持在线修改启用开关与灰度百分比，补齐 5 语种 i18n 文案。
  - [x] 接入「密钥状态」只读巡检面板（`GET /api/v1/admin/secrets/{resource}`）。
  - [x] 后端补齐受 `RequireBearerOnly("admin.runtimeconfig.write")` 保护的运行态基础设施重配与连通性测试接口及单元测试（[config_file_test.go](../../extensions/system/config/internal/store/config_file_test.go)、[admin_handler_test.go](../../extensions/domains/site/setup/internal/httpapi/admin_handler_test.go)），并在 `/system` 开放受控变更与重启生效引导。

---

### ISS-008 Console 后台 RBAC 页面缺失角色权限绑定界面，无法授权自定义运维角色

- **状态**：`fixed`（2026-12-07）
- **级别**：`P2`（权限管理闭环缺失）
- **影响端**：`console`
- **提出日期**：2026-12-07
- **复现现象**：
  - 在 Console「后台角色与 RBAC」（`/rbac`）中，管理员可创建自定义角色但无法为其绑定/解绑权限，导致自定义角色始终为空权限角色。
- **根因定位**：
  - 后端 [rbac/extension.json](../../extensions/domains/identity/rbac/extension.json#L159-L169) 与前端 `adminAPI.setRolePermissions` 均已就绪，但 [console/src/features/rbac/index.tsx](../../../console/src/features/rbac/index.tsx) 未提供权限配置 UI。
- **修复摘要**：
  - 新增 [console/src/lib/rbac-i18n.ts](../../../console/src/lib/rbac-i18n.ts) 为全部后端 `admin.*` 权限码提供按模块分组与 5 语种本地化说明。
  - 在 [console/src/features/rbac/index.tsx](../../../console/src/features/rbac/index.tsx) 为非 `super_admin` 角色增加「配置权限」弹窗（模块分组多选保存至 `PUT /api/v1/admin/rbac/roles/{roleId}/permissions`），锁定内置 `super_admin` 防止误删或误清空，并本地化权限码卡片展示。
- **验收标准**：
  - [x] 角色卡片新增「配置权限」弹窗，按模块分组展示人类可读权限说明并支持勾选保存。
  - [x] 权限码列表支持本地化友好名称展示，并保护内置 `super_admin` 角色防止误删或误清空权限。
  - [x] 专用 MongoDB 8 副本集与 Chromium 验证同一员工会话的权限变更：仅有读取权限时保存返回 403；管理员在 RBAC 页面为该自定义角色授予 `admin.system_update.manage` 后，员工可在系统更新页保存并回读新渠道。[浏览器端到端测试](../../tests/compat/console_update_role_test.go)

---

### ISS-009 Web 端 muted 主题令牌语义冲突导致全局多处渲染浅黑色块

- **状态**：`fixed`（2026-12-09）
- **级别**：`P2`
- **影响端**：`web`
- **提出日期**：2026-12-09
- **修复前现象与根因**：快捷键徽标和筛选按钮悬停时，背景与前景使用相同的文字色，浅色和深色主题下均难以辨认。
- **修复摘要**：恢复 `--muted` 的表面色语义，使旧表面色别名指向同一变量；文字与边框分别使用前景色和边框色。原扫描的 78 处候选包含名称前缀匹配，实际使用独立背景工具类的有 20 个文件、35 处。
- **验收**：
  - [x] 浅色和深色下，浏览器实测快捷键与筛选按钮悬停态的对比度分别为 4.81:1 和 5.59:1。
  - [x] 回归测试以 4.5:1 为下限，覆盖明暗主题及打印样式中的卡片、弹出层和背景。[主题样式](../../../web/src/styles/app.css) · [对比度测试](../../../web/src/theme-tokens.test.ts)

---

### ISS-010 Web 端个人访问令牌权限文案未生效并展示语言代码

- **状态**：`fixed`（2026-12-09）
- **级别**：`P2`
- **影响端**：`web`、`backend`
- **提出日期**：2026-12-09
- **修复前现象与根因**：PAT 名称中的冒号被 i18next 解释为命名空间分隔符。服务端误把翻译目录返回的语言代码当作权限说明，界面因此显示 `profile:read` 和 `zh-Hans`。
- **修复摘要**：Web 在 PAT 权限名称查询中按字面量解析冒号，并在语言切换时重新读取说明。服务端返回所选语言的说明文本。用户菜单与设置页采用统一名称。
- **验收**：
  - [x] 权限选择卡片与已签发令牌展示本地化权限名称；五种语言均有覆盖。[设置页测试](../../../web/src/features/settings/__tests__/SettingsPage.test.tsx)
  - [x] `GET /api/v1/pats/scopes` 在请求语言下返回权限说明。[HTTP 测试](../../extensions/domains/identity/pats/internal/http/handler_test.go)

---

### ISS-011 邮箱两步验证跳过发信校验与确认直接开启且无法关闭

- **状态**：`fixed`（2026-12-09）
- **级别**：`P0`
- **影响端**：`web`、`backend`、`console`
- **提出日期**：2026-12-09
- **修复前现象与根因**：旧接口直接启用邮箱验证，既未复核密码，也未验证投递。关闭操作的验证码用途在两端拼写不同。用户因此可能退出后无法登录。
- **修复摘要**：邮箱登记分为密码复核、真实投递和验证码确认。两端读取有效邮件配置的就绪状态；邮件不可用时提供本地化说明。后台提供 SMTP 配置和测试发信入口。内置超级管理员可在员工页经提权、确认和审计重置其他账号的因子。
- **验收**：
  - [x] 缺少配置或投递失败时不会启用因子。邮件配置就绪后，只有向当前绑定邮箱发送的登记验证码可以完成确认；自助关闭使用 `delete-email-2fa`。
  - [x] 重置撤销旧会话与因子，并支持使用同一请求 ID 重试。启用全员 MFA 的站点要求员工重新登记后登录，其他站点允许密码登录。[认证契约](../specs/http-and-auth.md) · [升级说明](../changelog/upgrades/v1-email-factor-enrollment.md)
  - [x] 本地 SMTP 收件器与完整 HTTP 服务覆盖绑定、关闭、重置和重新登录，并分别运行于 SQLite 同库、SQLite 分库和 MongoDB 副本集同库部署。[集成测试](../../tests/compat/factor_recovery_test.go) · [控制台重置测试](../../../console/src/features/users/factor-reset.test.tsx)

---

### ISS-012 Web 与 Console 存在缺失 i18n 键及残留硬编码文案

- **状态**：`fixed`（2026-12-09）
- **级别**：`P2`
- **影响端**：`web`、`console`
- **提出日期**：2026-12-09
- **修复前现象与根因**：空间切换器引用了缺失键；日语和韩语仍有英文版本标签、监控术语，Console 的二次验证标签写死为英文。已有语言包键集合校验无法识别所有语种同时遗漏的调用键。
- **修复摘要**：空间切换器复用已有工作台译文，补齐版本、监控与验证文案。两端测试命令均使用 i18next-cli 核对静态调用，并校验五种语言的键集合。
- **验收**：
  - [x] 两端五语资源、静态引用以及 PAT 动态权限名称分别有测试覆盖。[Web 检查配置](../../../web/i18next.config.ts) · [Console 检查配置](../../../console/i18next.config.ts)

---

### ISS-013 站点品牌与公开运行时配置契约失配导致前端未生效

- **状态**：`fixed`（2026-12-09）
- **级别**：`P1`
- **影响端**：`web`、`console`、`backend`
- **提出日期**：2026-12-09
- **修复前现象与根因**：公开配置的品牌字段位于响应根部，旧客户端却尝试从嵌套对象读取。认证、预览、PAT 与功能字段也存在命名漂移。Console 使用静态品牌，初始化写入失败时没有提示。
- **修复摘要**：以公开接口 OpenAPI 生成两端共用的 TypeScript 类型。Web 的登录、顶栏和公开分享页、Console 的登录和侧边栏，以及浏览器标题和图标，读取同一份配置。无个人语言偏好时使用站点默认语言。Console 保存或回滚后重新读取公开配置，初始化品牌写入失败会提示管理员。
- **验收**：
  - [x] 两端读取 Go HTTP 处理器验证的公共配置样例，覆盖品牌、公告、认证、存储、PAT、预览、实时连接与功能字段。[OpenAPI](../../extensions/domains/site/runtimeconfig/openapi.yaml) · [服务端响应测试](../../extensions/domains/site/runtimeconfig/internal/http/public_site_test.go)
  - [x] 页面展示配置的品牌、标语、页脚和支持邮箱。使用真实后端和两个独立浏览器会话，验证了 Console 保存和回滚后，匿名 Web 登录页刷新即显示对应站点名称和标题。[Web 契约测试](../../../web/src/lib/api/siteConfig.test.ts) · [Console 浏览器测试](../../../console/src/lib/site-config.test.tsx)

---

### ISS-014 公开地址错误污染同源预览下载流导致分享预览与图片加载失败

- **状态**：`fixed`（2026-12-09）
- **级别**：`P1`
- **影响端**：`backend`、`web`、`console`、`desktop-win`
- **提出日期**：2026-12-09
- **修复前现象与根因**：预览、下载和本地上传把品牌公开地址拼进服务内路径。Web 在流请求失败时显示格式提示，图片灯箱缺少加载和重试反馈。
- **修复摘要**：内置存储签发相对路径，Web 与桌面按当前服务入口解析。邮件登录继续使用站点公开地址，分享弹窗默认复制当前入口，并在两者不同时提供对外地址。
- **验收**：
  - [x] 在配置外部公开地址的独立服务上，Markdown 分享、图片预览及原文件下载返回预期字节。真实浏览器在非回环 HTTP 和 HTTPS 代理入口均能读取正文，独立浏览器复用流地址均收到 403。桌面上传 PNG 后可在空间读取同一文件。[独立服务回归](../../tests/compat/kanri_e2e_test.go) · [对象存储驱动测试](../../extensions/integrations/objectstorage/internal/factory/driver_test.go)
  - [x] 空正文、流请求失败、权限不足和不支持的格式分别展示。图片提供加载、失败与重试反馈。[分享页测试](../../../web/src/features/shares/__tests__/ShareLandingPage.test.tsx)
  - [x] 初始化向导和品牌表单说明公开地址可留空。分享弹窗区分当前和公开入口，邮件登录链接采用已配置的对外入口。[分享弹窗测试](../../../web/src/features/shares/__tests__/ShareModal.test.tsx) · [邮件登录测试](../../extensions/domains/identity/verification/magic_link_test.go)

---

### ISS-015 Markdown 编辑器附件协议被清洗剥离且非图片附件交互与渲染缺失

- **状态**：`fixed`（2026-12-09）
- **级别**：`P1`
- **影响端**：`web`、`backend`、`console`
- **提出日期**：2026-12-09
- **修复前现象与根因**：Markdown 的 URL 转换和 HTML 清洗丢弃了内部节点引用。上传入口总是生成图片语法，非图片附件和历史文档中的 PDF 因此出现裂图。
- **修复摘要**：工具栏、粘贴和拖放共用同级目录上传和引用插入逻辑。Markdown URL 转换和 HTML 清洗验证节点引用后，渲染器按文件类型展示图片、PDF 或附件卡片。分享管理员从已保存正文的直接引用中逐项授权，站点管理员可在 Console 控制附件分享和阅读有效期。
- **验收**：
  - [x] 在 Chromium 中连接实际 MongoDB 服务，通过工具栏插入图片、粘贴 ZIP、拖入 PDF，验证同级节点、文件命名和保存后的阅读视图。图片采用图片语法，其他文件使用独立链接段落。旧的 PDF 图片语法也可打开预览。[编辑测试](../../../web/src/features/editor/attachmentMarkdown.test.tsx) · [上传测试](../../../web/src/lib/api/assets.test.ts)
  - [x] 分享正文和附件共用一次访问计数。撤销分享、移除附件或关闭站点附件开关后，已签发的文件流会重新核验权限。删除正文引用再重新插入后，需要重新授权。MongoDB 与 PostgreSQL 运行同一组 HTTP 回归。[跨库分享测试](../../tests/compat/share_storage_test.go) · [分享契约](../specs/http-and-auth.md)

---

### ISS-016 资料空间水印模板前后端占位符语法不一致导致字面量泄漏

- **状态**：`fixed`（2026-12-09）
- **级别**：`P2`
- **影响端**：`console`、`backend`、`web`
- **提出日期**：2026-12-09
- **修复前现象与根因**：Console 提供的双花括号模板与后端替换规则不同，用户名及日期在阅读和分享页面残留花括号。
- **修复摘要**：服务端统一提供默认模板、变量目录、示例和最终水印文本。兼容已保存的双花括号模板。IP 变量从可信请求上下文取值，仅在模板选用时显示。
- **验收**：
  - [x] Console 获取默认值和变量列表，使用示例身份预览。旧空间模板可直接渲染。服务端与 Console 测试覆盖规范变量及历史别名。[模板测试](../../extensions/domains/library/spaces/internal/spaces/watermark_test.go) · [Console 测试](../../../console/src/features/spaces/watermark.test.tsx)
  - [x] 当前文件、历史版本、目录说明、分享和 PDF 渲染均消费服务端水印。浏览器验证了管理台示例与 Web 阅读效果。[空间集成测试](../../extensions/domains/library/spaces/watermark_integration_test.go) · [Web 水印测试](../../../web/src/components/__tests__/WatermarkShield.test.tsx)

---

### ISS-017 非回环明文 HTTP 部署下会话 Cookie 被浏览器拒收导致无法登录且报错误导

- **状态**：`fixed`（2026-12-10）
- **级别**：`P1`（核心功能阻断）
- **影响端**：`backend`、`console`、`web`
- **提出日期**：2026-12-10
- **修复前现象与根因**：`platform.sessionguard` 始终签发带 `Secure` 属性的 `kanri_session`，非回环明文 HTTP 浏览器会静默丢弃该 Cookie。登录后紧随的 `/api/v1/me` 返回 `401 auth.unauthenticated`，Console 直接将其原样弹出，Web 的 `refreshMe()` 则吞掉异常形成重定向死循环；部署脚本在代理模式下亦未对非回环 `http://` 入口做前置拦截或提示。
- **修复摘要**：
  - 后端在 `platform.sessionguard.cookies` 新增 `AUTH_SESSION_COOKIE_SECURE`（默认 `true`，`SERVER_TLS_MODE=direct` 下禁止设为 `false`），`CookiePolicy` 升级为请求感知的 `SetSessionForRequest` / `ClearSessionForRequest` 与策略化 `ReadSession`：显式启用 `false` 且请求为明文 HTTP 时签发并接受独立的 `kanri_session_http`（无 `Secure`，保留 `HttpOnly` + `SameSite=Lax`），HTTPS 请求始终签发 `kanri_session` 并拒绝 `kanri_session_http`。
  - `accounts` 全量登录/注册/初始化/登出端点与 `setup/apply` 透传协议上下文；`GET /api/v1/system/setup/status` 与 `GET /api/v1/bootstrap` 动态下发 `sessionCookieSecure`，Setup Mode 装配同步纳入 `platform.sessionguard.cookies`。
  - 部署生成器 [deploygen](../../tools/deploygen/deploy.sh.tmpl) 新增 `--session-cookie-secure` 专用参数：默认 `true` 下遇到非回环 `http://` 前置阻断并给出指引，显式 `false` 时透传 `AUTH_SESSION_COOKIE_SECURE=false` 并输出安全提示；Console/Web 部署脚本在非回环 `http://` 时输出对应提示，并同步更新 [部署文档](../../../deploy/README.md) 与 [认证契约](../specs/http-and-auth.md)。
  - Console（`/setup`、`/bootstrap`、`/sign-in`）与 Web（`/login`、`/auth/magic-link`）接入前置非安全 HTTP 警示横幅与「登录成功但 `/api/v1/me` 返回 401」Cookie 拒收诊断提示，Web `refreshMe()` 改为向上抛出异常消除死循环；Console `/system` 基础设施卡片动态展示当前会话 Cookie 策略，两端 5 语种 locale 补齐。
- **验收**：
  - [x] 默认 `SecureOnly` 策略、明文 HTTP 隔离 Cookie（`kanri_session_http`）、HTTPS 拒绝 `kanri_session_http`、`SERVER_TLS_MODE=direct` 冲突拒绝与全链路 Setup 热切换验证通过。[Cookie 策略测试](../../extensions/platform/sessionguard/internal/cookie/policy_test.go) · [守卫测试](../../extensions/platform/sessionguard/internal/guard/modern_test.go) · [Setup 端到端测试](../../tests/compat/zero_config_setup_test.go)
  - [x] 部署脚本默认阻断非回环 HTTP、禁止直连 TLS 搭配 `false`、显式 `false` 透传变量与前端警告均通过校验。[部署脚本测试](../../tools/deploygen/installer_test.go)
  - [x] Console 与 Web 前置警示横幅、登录 200 + `/me` 401 诊断提示、五语 `i18next-cli` 键校验与生产构建全部通过。[Console 登录测试](../../../console/src/features/auth/sign-in.test.tsx) · [Web 登录测试](../../../web/src/features/auth/__tests__/LoginForm.test.tsx)
