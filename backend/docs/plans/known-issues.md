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
| [ISS-018](#iss-018-yjs-实时协同日志无压缩截断票据仅存进程内存且绕过审批闸口) | `P0` | `security` / `bug` / `scale` | `backend` | `open` | Yjs 协同删除历史更新前不做 CRDT 状态压缩、协同票据存于进程内 map 破坏多节点、自动归档配置未接线、且协同归档直接绕过目录 `approvalRequired` 策略 |
| [ISS-019](#iss-019-文档审批未校验指定审批人且先发布正式版本后改状态存在并发竞态) | `P1` | `security` / `bug` | `backend` | `open` | `canApprove()` 忽略 `reviewerAccountIds` 仅按 `manage_acl` 放行；`Approve()` 先提交正式文件版本再更新审批状态，并发审批或中途崩溃可致重复发布 |
| [ISS-020](#iss-020-纯-go-文档预览剥离非-ascii-字符且-pdf-水印硬编码拉丁字体导致-cjk-失效) | `P1` | `bug` / `i18n` | `backend` | `open` | 无 Gotenberg 时纯 Go Office 预览通过 `sanitizeASCII` 将所有 CJK 字符替换为空格；`WatermarkPDF` 硬编码 Helvetica 导致中文员工姓名水印渲染异常，且预览缓存无淘汰机制 |
| [ISS-021](#iss-021-全文检索丢弃正文高亮片段存在-n1-回表风暴及嵌入式索引跨进程锁冲突) | `P1` | `bug` / `perf` | `backend`, `web` | `open` | `spaces.SearchNodes` 丢弃全文引擎返回的 `Snippet` 与 `Score`；搜索热路径逐条回表 `GetNodeDetail`（最多 500 次）、按字节截断 UTF-8，且默认嵌入式 Bleve 无法在多进程/多副本间共享 |
| [ISS-022](#iss-022-桌面同步清单每页全扫空间且子树筛选晚于分页导致越界返回) | `P1` | `bug` / `security` / `perf` | `backend` | `open` | `GetSyncManifest` 每次分页均加载全空间活跃节点与 ACL；`filterManifestSubtree` 在分页切片后执行，目标根目录不在当前页时会原样返回整页未过滤节点 |
| [ISS-023](#iss-023-console-员工详情页-pat团队与活跃会话存在三处实态-dto-契约漂移) | `P1` | `contract` / `bug` | `console` | `open` | Console 员工详情页手写 DTO 与后端实际字段失配：单条吊销 PAT 请求 `/tokens/undefined`、所属团队渲染空白 `()`、活跃会话 IP 与最后活跃时间恒为 `—` |
| [ISS-024](#iss-024-console-提权-bearer-过期触发整站登出非管理员无权兜底放行且缺失-acl-二次验证入口) | `P1` | `auth` / `security` / `ux` | `console` | `open` | 任意 React Query 401（含提权 Bearer 过期）均清空会话并跳回登录；空权限数组导致普通员工看到全量导航；开启 `requireStepUpOnAclChange` 后 `/acl` 缺少解锁入口导致管理员自锁 |
| [ISS-025](#iss-025-web-单片续传提交旧会话-id超百条目录上传冲突失灵且登出未清理上传队列) | `P1` | `bug` | `web` | `open` | 单片续传重建会话后仍用旧 `activeUploadId` 调用完成与中止接口；目录上传与覆盖查找硬编码仅查第 1 页 100 条；用户登出后未清空 `useUploadQueueStore` 导致上传跨账号残留 |
| [ISS-026](#iss-026-web-编辑器双链自动补全数据源恒为空且自动保存开关未接落盘逻辑) | `P2` | `bug` / `ux` | `web` | `open` | `internalLinkCompletion` 读取的 `flatPages` 始终为空数组导致 `[...]` 与 `[[...]]` 补全失效；工具栏自动保存勾选框未绑定任何持久化逻辑，刷新或崩溃直接丢稿 |
| [ISS-027](#iss-027-web-窄屏目录大纲消失可下载水印文档被打印样式隐藏且多处交互缺少无障碍语义) | `P2` | `ux` / `a11y` | `web` | `open` | `<1280px` 视口隐藏侧栏 TOC 且正文 TOC 硬编码关闭导致窄屏完全无大纲；`@media print` 隐藏所有带水印文档影响有下载权限者打印；文件列表行与大量图标按钮缺少键盘访问与本地化 `aria-label` |
| [ISS-028](#iss-028-console-多处列表与下拉硬编码百条截断错误静默呈空且高危操作缺确认) | `P2` | `ux` / `contract` | `console` | `open` | 员工/部门/空间/角色/特性开关等下拉与列表硬编码 `pageSize: 100` 且无分页；多页面吞掉 `isError` 伪装为空列表；特性急停、配置回滚、角色覆盖、ACL/PAT 删除与立即 GC 缺少二次确认 |
| [ISS-029](#iss-029-ci-缺少-pr-门禁与前端静态检查发布未产出签名更新源且容器指标仅回环监听) | `P2` | `ops` / `ci` | `backend`, `console`, `web`, `deploy` | `open` | GitHub Workflows 仅监听 `push` 到 `main`/标签，PR 无自动检查且未跑前端 Lint/Knip；发布流程未启用 `-audit` 与 `-publish-feed`；`/metrics` 硬限回环地址导致容器外 Prometheus 无法采集 |
| [ISS-030](#iss-030-对象存储缺少位置归属头像脱离拓扑声明且实时网关缓存路由过早求值失效) | `P1` | `architecture` / `bug` | `backend` | `open` | `storage_blobs` 未记录物理 `storeId`，热切对象存储即导致旧文件 404 与假去重；`profiles` 头像未声明 `KindBlob` 脱离拓扑与 GC；`realtime/gateway` 装配期提前求值缓存路由恒获 `nil` |

---

## 待修复清单

### ISS-018 Yjs 实时协同日志无压缩截断、票据仅存进程内存且绕过审批闸口

- **状态**：`open`
- **级别**：`P0`（数据一致性与安全边界缺陷）
- **影响端**：`backend`
- **发现日期**：2026-12-10
- **问题定位**：
  - [locks/internal/store/store.go](../../extensions/domains/library/locks/internal/store/store.go#L1075-L1084) 中 `appendUpdate()` 超过 `maxHistory` 时直接删除 `seq < seq - maxHistory` 的历史更新记录，未先将其合并压缩为完整的 Yjs 状态基线，导致后续新加入协作者无法正确重建文档状态；`broadcastLocal()` 在客户端发送缓冲满时静默丢帧，造成 CRDT 状态分叉。
  - [locks/internal/store/store.go](../../extensions/domains/library/locks/internal/store/store.go#L744-L757) 将一次性协同票据保存在进程内 `map` 中，多节点无粘性路由下 `POST /collab/session` 与 `GET /collab/ws` 跨实例必报 `401`。
  - `CreateCollabSession` 与 `ArchiveCollabSnapshot` 未校验目录策略 `approvalRequired`，允许普通编辑者通过协同归档直接绕过审批流发布正式版本；`ArchiveIntervalSeconds` 配置项从未接入调度器；[collab.go](../../extensions/domains/library/locks/internal/httpapi/collab.go#L31) 设置 `InsecureSkipVerify: true` 跳过 Origin 校验；`AcquireLock` 存在非原子竞态且 `CheckWriteAllowed` 在存储异常时 fail-open。
- **验收标准**：
  - [ ] 历史更新修剪前必须先完成 CRDT 状态快照压缩，发送缓冲区溢出时主动断开慢客户端触发重同步而非静默丢帧。
  - [ ] 协同票据改存分布式缓存（复用 `realtime/gateway` 模式），`ArchiveIntervalSeconds` 接入定时归档作业，移除 `InsecureSkipVerify: true` 并按可信源策略校验 WebSocket Origin。
  - [ ] 在启用 `approvalRequired` 的目录中拦截协同直发（或转交审批草稿），`AcquireLock` 改为原子条件写入，锁校验遇存储异常保持 fail-closed。
  - [ ] 补充跨节点票据、历史压缩回放、审批拦截与并发抢锁负向测试。

---

### ISS-019 文档审批未校验指定审批人且先发布正式版本后改状态存在并发竞态

- **状态**：`open`
- **级别**：`P1`（权限边界与并发正确性缺陷）
- **影响端**：`backend`
- **发现日期**：2026-12-10
- **问题定位**：
  - [approvals/internal/store/store.go](../../extensions/domains/library/approvals/internal/store/store.go#L588-L597) 中 `canApprove()` 仅判断 `SuperAdmin || capManageACL`，完全忽略审批单指定的 `doc.ReviewerAccountIDs`，导致被指定的非 `manage_acl` 审批人被拒（403）而未指定的空间管理员可越权审批。
  - [approvals/internal/store/store.go](../../extensions/domains/library/approvals/internal/store/store.go#L676-L725) 中 `Approve()` 先调用 `versionWriter.CommitFileVersion` 发布正式文件版本，随后才以 `status == pending` 条件更新审批单；并发批准或中间失败可能造成同一审批单被重复发布或已发布但状态仍为 `pending`。
- **验收标准**：
  - [ ] 明确并执行 `ReviewerAccountIDs` 鉴权规则（指定审批人列表非空时允许名单内审批人操作并约束越权审批，超级管理员按治理策略兜底）。
  - [ ] 批准流程先原子抢占中间态（如 `pending -> publishing`）或纳入同库事务/幂等发布键，再提交文件版本并落终态 `approved`，失败时可安全回滚或重试恢复。
  - [ ] 新增并发双审批竞态测试与指定审批人权限矩阵测试。

---

### ISS-020 纯 Go 文档预览剥离非 ASCII 字符且 PDF 水印硬编码拉丁字体导致 CJK 失效

- **状态**：`open`
- **级别**：`P1`（核心预览与防泄密功能缺陷）
- **影响端**：`backend`
- **发现日期**：2026-12-10
- **问题定位**：
  - [docconverter/internal/engine/convert.go](../../extensions/integrations/docconverter/internal/engine/convert.go#L210-L253) 中纯 Go 文本转 PDF 回退路径先调用 `sanitizeASCII()`，将所有 `rune >= 160`（全部中文、日文、韩文及扩展字符）替换为空格，导致未部署外部 Gotenberg 时 CJK Office 文档预览几乎空白。
  - [docconverter/internal/engine/pdf.go](../../extensions/integrations/docconverter/internal/engine/pdf.go#L46) 中 `WatermarkPDF()` 硬编码 Base-14 `font:Helvetica`，不支持 CJK 字符，中文员工姓名与空间名水印渲染异常；非分享预览在转换或加水印失败时会静默回退原文件流；`preview_artifacts` 无 TTL/LRU 淘汰，衍生预览 Blob 永久阻止 CAS GC 回收。
- **验收标准**：
  - [ ] 内置或按需加载兼容 CJK 的开源可商用字体（如 Noto Sans / 等效 permissive 字体子集或外置字体路径配置）用于纯 Go PDF 预览与动态 PDF 水印，确保中/日/韩/英字符均正确渲染。
  - [ ] 明确强制水印场景下加水印失败的 fail-closed 行为，避免回退无水印原文流。
  - [ ] 为 `preview_artifacts` 增加可配置保留周期/LRU 清理任务，并在源节点彻底清除后释放对应衍生 Blob 引用。

---

### ISS-021 全文检索丢弃正文高亮片段、存在 N+1 回表风暴及嵌入式索引跨进程锁冲突

- **状态**：`open`
- **级别**：`P1`（核心能力断层与性能瓶颈）
- **影响端**：`backend`、`web`
- **发现日期**：2026-12-10
- **问题定位**：
  - [spaces/internal/store/store.go](../../extensions/domains/library/spaces/internal/store/store.go#L1661-L1675) 消费全文检索结果后直接经 `toNode(d, dec)` 转换，丢弃了 `search/engine` 已计算好的 `hit.Snippet` 与 `hit.Score`，前端无法展示正文命中高亮。
  - [search/engine/internal/store/store.go](../../extensions/domains/search/engine/internal/store/store.go#L186-L237) 在 ACL 后过滤阶段循环调用 `GetNodeDetail`（单次查询最多 500 次串行 DB 往返），随后 `spaces` 又重复查库并二次 `EvaluateBatch`；正文抽取在 256 KiB 处按字节切片可能截断多字节 UTF-8；`Document.Path` 未写入且重建索引遗漏目录；Bleve `DeleteBySpace` 上限 5,000 条且默认本地文件锁在 `cmd/server` 与 `cmd/async-worker` 混跑或多副本下冲突。
- **验收标准**：
  - [ ] `GET /api/v1/search` 响应结构新增可选 `snippet`、`score` 与 `path` 字段（无 `preview` 权限继续剥离片段），Web 搜索面板与命令面板渲染正文高亮片段与分页。
  - [ ] 消除搜索热路径中的逐条 `GetNodeDetail` N+1 查询与重复 ACL 计算，修复按符文安全截断 UTF-8、`DeleteBySpace` 分批清理与目录节点索引。
  - [ ] 明确嵌入式 Bleve 与独立 `async-worker` / 多副本部署的互斥检测与切换至 Meilisearch/OpenSearch 的运行期提示。

---

### ISS-022 桌面同步清单每页全扫空间且子树筛选晚于分页导致越界返回

- **状态**：`open`
- **级别**：`P1`（协议正确性与扩展性缺陷）
- **影响端**：`backend`
- **发现日期**：2026-12-10
- **问题定位**：
  - [spaces/internal/store/sync_engine.go](../../extensions/domains/library/spaces/internal/store/sync_engine.go#L34-L96) 中 `GetSyncManifest()` 每次分页请求都加载空间内全部活跃节点并全量计算 ACL，最后再按 `cursor` 与 `limit` 截断，大空间同步呈 `O(N^2)` 退化。
  - [offline_handlers.go](../../extensions/domains/sync/desktop/internal/httpapi/offline_handlers.go#L24-L45) 中 `filterManifestSubtree()` 在分页结果上查找 `rootNodeID` 对应的路径前缀；当 `rootNodeID` 未落入当前页时 `targetPrefix` 为空，直接返回整页未过滤节点。
- **验收标准**：
  - [ ] 将 `cursor`、子树祖先条件（基于 `ancestorIds` / `rootNodeID`）下推至数据层查询，避免每页全表扫描与分页后过滤错漏。
  - [ ] 消除 `GetSyncChanges()` 中的逐节点 N+1 读取，并补充跨页子树同步回归测试。

---

### ISS-023 Console 员工详情页 PAT、团队与活跃会话存在三处实态 DTO 契约漂移

- **状态**：`open`
- **级别**：`P1`（核心治理功能阻断）
- **影响端**：`console`
- **发现日期**：2026-12-10
- **问题定位**：
  - [admin-api.ts](../../../console/src/lib/admin-api.ts#L54-L76) 与 [user-detail-sheet.tsx](../../../console/src/features/users/user-detail-sheet.tsx#L444-L580) 手写类型与后端真实 JSON 失配，单元测试因 mock 了漂移结构而未拦截：
    1. PAT 列表接口返回 `id` / `tokenPrefix`，Console 读取 `tokenId` / `prefix`，导致单条吊销发出 `DELETE .../tokens/undefined`。
    2. 员工团队接口返回 `{ team, role }[]`，Console 按扁平 `Team[]` 读取 `tm.teamId` / `tm.name` / `tm.kind`，渲染为空白 `()` 徽标。
    3. 活跃会话接口返回 `maskedIp` / `geoCity` / `lastSeenAt`，Console 读取 `ip` / `lastUsedAt`，始终显示 `—`。
    4. 管理员重置密码与全量登出返回的 `sessionsRevoked` / `revokedSessions` 字段名亦与前端提示判断不一致。
- **验收标准**：
  - [ ] 对齐员工详情页会话、PAT、团队与重置密码响应契约（优先接入全量 OpenAPI TypeScript 类型生成）。
  - [ ] 使用真实 Go 后端响应样例或集成测试覆盖员工详情页 4 个页签的展示与单条 PAT 吊销。

---

### ISS-024 Console 提权 Bearer 过期触发整站登出、非管理员无权兜底放行且缺失 ACL 二次验证入口

- **状态**：`open`
- **级别**：`P1`（鉴权体验与权限门禁缺陷）
- **影响端**：`console`
- **发现日期**：2026-12-10
- **问题定位**：
  - [query-client.ts](../../../console/src/lib/query-client.ts#L28-L34) 在任意 Query 返回 `401` 时清空缓存并强制跳回 `/sign-in`，导致仅需提权 Bearer 的请求（如密钥概览、存储绑定预演）在 15 分钟 Sudo 过期时直接把管理员整站踢出登录；此外在锁回 Sudo 会话后，`secrets-panel` 已揭示的明文结果未同步清空。
  - [sidebar-data.ts](../../../console/src/components/layout/data/sidebar-data.ts#L31) 在 `permissions.length === 0` 时返回 `true`，且登录布局未校验是否拥有任一控制台权限，普通员工登录管理台可看到全部菜单并满屏触发 `403`。
  - 开启 `security.dlp.requireStepUpOnAclChange` 后，后端 ACL 写接口返回 `403 acl.step_up_required`，但 [acl/index.tsx](../../../console/src/features/acl/index.tsx) 未接入 `/api/v1/security/step-up/*` 弹窗且未展示继承生效的 `effective` 目录策略，同时编辑规则到期时间存在 UTC 与本地时区偏移。
- **验收标准**：
  - [ ] 区分普通会话 `401` 与提权 Bearer `401`（过期仅重置 Sudo 状态并提示重新解锁，不登出主会话），锁定 Sudo 时立即清空已揭示密钥状态。
  - [ ] 移除 `permissions.length === 0` 放行兜底，无任一 `admin.*` 权限的登录主体展示明确的无控制台访问权限引导页。
  - [ ] 在 Console `/acl` 集成 DLP Step-Up 弹窗、展示继承生效策略并修复到期时间时区转换。

---

### ISS-025 Web 单片续传提交旧会话 ID、超百条目录上传冲突失灵且登出未清理上传队列

- **状态**：`open`
- **级别**：`P1`（上传可靠性与多账号隔离缺陷）
- **影响端**：`web`
- **发现日期**：2026-12-10
- **问题定位**：
  - [storage.ts](../../../web/src/lib/api/storage.ts#L320-L372) 在单片上传续传重建 `fresh` 会话并向 `fresh.uploadGrant.url` 写入字节后，未将 `activeUploadId` 更新为 `fresh.uploadId`，随后仍用过期 `activeUploadId` 调用 `completeUploadSession` / `abortUploadSession`。
  - [uploadManager.ts](../../../web/src/lib/upload/uploadManager.ts#L184-L194) 查找重名文件与目标目录时硬编码 `listTree(..., { page: 1, pageSize: 100 })`，目录超过 100 项时静默漏判重名与已有目录。
  - [session.ts](../../../web/src/stores/session.ts#L214-L228) 登出时未中止并重置 `useUploadQueueStore`，切换账号后前序上传任务继续滞留；`DesignToggle` 在登录页未登录态也会发出 `PATCH /api/v1/me/settings`。
- **验收标准**：
  - [ ] 单片续传重建会话后同步更新 `activeUploadId`，并补充单元测试验证完成与中止均使用新会话 ID。
  - [ ] 目录上传查找重名/子目录支持完整分页遍历或按名称精确探测，避免 100 项后误判。
  - [ ] 登出时中止并清空上传队列；未登录态切换主题仅写本地存储，不发远端配置请求。

---

### ISS-026 Web 编辑器双链自动补全数据源恒为空且自动保存开关未接落盘逻辑

- **状态**：`open`
- **级别**：`P2`（核心编辑体验缺陷）
- **影响端**：`web`
- **发现日期**：2026-12-10
- **问题定位**：
  - [internalLinkCompletion.ts](../../../web/src/features/editor/internalLinkCompletion.ts#L120-L150) 依赖 `useTreeStore.getState().flatPages`，而 `tree.ts` 仅初始化为空数组从未填充，导致 `[...]` 与 `[[...]]` 补全永久失效；预览区解析 `[[Title]]` 也仅覆盖当前已展开目录且带 `.md` 后缀。
  - [MarkdownToolbar.tsx](../../../web/src/features/editor/MarkdownToolbar.tsx#L586-L598) 渲染的自动保存开关绑定了 `autoSave` 状态，但没有任何本地草稿落盘或定时保存执行逻辑；标题工具栏命令对已有 `#` 标题行会重复前置 `#`。
- **验收标准**：
  - [ ] 对接后端轻量化节点补全索引（或空间树索引）填充补全数据源，并兼容去扩展名与跨目录匹配。
  - [ ] 实现真实本地草稿自动保存与恢复（或在未启用前隐藏无效开关），修复标题命令重复叠加 `#`。

---

### ISS-027 Web 窄屏目录大纲消失、可下载水印文档被打印样式隐藏且多处交互缺少无障碍语义

- **状态**：`open`
- **级别**：`P2`（响应式、打印与无障碍体验缺陷）
- **影响端**：`web`
- **发现日期**：2026-12-10
- **问题定位**：
  - [index.css](../../../web/src/index.css#L595-L600) 在 `<1280px` 隐藏 `.app-layout__toc-pane`，同时 [DocumentView.tsx](../../../web/src/features/workspace/DocumentView.tsx#L585) 将正文内 `showToc` 硬编码为 `false`，导致平板、手机与窄屏笔记本完全无法查看文档大纲。
  - [index.css](../../../web/src/index.css#L3805-L3809) 打印样式无条件隐藏 `[data-watermark-active='true']`，即使当前用户具备 `canDownload: true` 也会打出空白页。
  - [FolderView.tsx](../../../web/src/features/workspace/FolderView.tsx#L663) 与分享目录表直接将点击绑在 `<tr>` 上且无键盘焦点支持；编辑器工具栏与侧栏大量纯图标按钮缺少本地化 `aria-label`；表单 `<Label>` 缺少 `htmlFor` 绑定；分享文本预览使用 `credentials: 'same-origin'` 在跨源 API 下丢失登录态。
- **验收标准**：
  - [ ] `<1280px` 视口提供抽屉式或浮动 TOC 入口；打印样式仅阻止 `canDownload === false` 的受限文档，允许有下载权限者正常打印。
  - [ ] 补齐表格行键盘导航、图标按钮本地化 `aria-label`、表单 `htmlFor` 关联与分享文本预览 `credentials: 'include'`。

---

### ISS-028 Console 多处列表与下拉硬编码百条截断、错误静默呈空且高危操作缺确认

- **状态**：`open`
- **级别**：`P2`（大组织可用性与防误操作缺陷）
- **影响端**：`console`
- **发现日期**：2026-12-10
- **问题定位**：
  - 员工下拉、部门树、空间列表、RBAC 角色/权限、特性开关、同步终端、任务历史与维护报告多处硬编码 `pageSize: 100` 或忽略 `PageMeta`，超过 100 名员工的组织在下拉中无法选中后续员工；员工与邀请搜索未防抖。
  - 多个列表与面板未处理 `isError`，接口 `403`/`500` 时静默渲染“暂无数据”；`cluster-health-panel` 加载态闪烁红色 `unhealthy` 徽标；错误页、命令菜单与部分面板残留硬编码英文及开发命令 `cd backend && make run`。
  - 特性开关急停、运行时配置回滚、角色模板覆盖、单条 ACL/PAT/团队成员删除与立即触发 GC 均未设二次确认弹窗；基础设施工单重配缺少 PostgreSQL 选项，且未透传后端 `requiresRestart` 提示。
- **验收标准**：
  - [ ] 所有主列表与选择器支持真实分页或远程防抖搜索，消除 100 条硬上限。
  - [ ] 统一区分加载态、错误态（含重试按钮）与空态，清除硬编码英文与开发命令残留。
  - [ ] 为全部破坏性或全局生效运维操作增加确认守卫，补齐重配 PostgreSQL 与重启提示。

---

### ISS-029 CI 缺少 PR 门禁与前端静态检查、发布未产出签名更新源且容器指标仅回环监听

- **状态**：`open`
- **级别**：`P2`（工程质量门禁与生产可观测缺陷）
- **影响端**：`backend`、`console`、`web`、`deploy`
- **发现日期**：2026-12-10
- **问题定位**：
  - [backend.yml](../../../.github/workflows/backend.yml) 与 [release.yml](../../../.github/workflows/release.yml) 仅配置了 `push` 触发，Pull Request 阶段无自动验证，且双端 `eslint`、`prettier --check` 与 `knip` 未接入任何 CI 流程。
  - [release.yml](../../../.github/workflows/release.yml#L88) 调用 `localrelease -target all` 时未启用 `-audit`（SBOM/漏洞扫描）与 `-publish-feed`（签名 `Update Feed v1`），导致 Console 系统更新页缺乏官方签名更新源。
  - [metrics.go](../../extensions/system/http/metrics.go#L26-L29) 强制要求 `TELEMETRY_METRICS_LISTEN` 为回环地址，在 Docker 桥接网络下容器外部 Prometheus 无法直接采集指标。
- **验收标准**：
  - [ ] 补齐 `pull_request` CI 流水线并纳入双端 Lint、格式校验、死代码检查与契约生成一致性验证。
  - [ ] 发布流水线产出并校验 SBOM、漏洞审计报告与签名 `Update Feed v1` 资产。
  - [ ] 为 `/metrics` 提供显式内网监听白名单或鉴权机制，配套容器采集说明与测试。

---

### ISS-030 对象存储缺少位置归属、头像脱离拓扑声明且实时网关缓存路由过早求值失效

- **状态**：`open`
- **级别**：`P1`（多存储切换数据可达性与跨副本实时连接缺陷）
- **影响端**：`backend`
- **发现日期**：2026-12-11
- **问题定位**：
  - [blobs/internal/store/store.go](../../extensions/domains/storage/blobs/internal/store/store.go#L34-L44) 中 `blobDoc` 不记录物理 `storeId`，预览/下载流直接拼接路径读取当前 `roles.blob`；热切对象存储后历史文件全部 404，且上传预检与 `resurrectExistingBlob` 仅检查数据库记录，会对不存在于新池的历史哈希返回假去重秒传。
  - [profiles/internal/store/store.go](../../extensions/domains/identity/profiles/internal/store/store.go#L205-L215) 仅在 `DomainDescriptor.Needs` 中声明 `KindDatastore`，但头像读写调用了 `BlobRouter.For("domains.profiles")`，导致头像脱离 Console `/storage` 覆盖矩阵、`PreviewBindings` 校验、容量统计与 GC 治理。
  - [gateway/extension.go](../../extensions/domains/realtime/gateway/extension.go#L59-L63) 在装配期（`system.storage.registry.Init` 打开存储前）即调用 `in.CacheRouter.For("domains.gateway")`，导致 `remoteCache` 永久捕获 `nil`，多副本 WS 票据无法共享；同时 [cachestore/internal/store/driver.go](../../extensions/integrations/cachestore/internal/store/driver.go#L117-L127) 中 `memory` 缓存驱动返回非空 `noopRemoteCache{}`，若改为延迟求值会导致 `tickets.Store` 跳过本地 `hotcache` 而使所有握手票据失效。
- **验收标准**：
  - [ ] 引入对象位置归属（`blob_placements` 或等效位置账本），确保多池并存或切换时按真实物理位置读取并校验新池物理存在性后再触发去重秒传。
  - [ ] 为 `domains.profiles` 补齐 `KindBlob` 存储声明并将 `avatars/` 纳入对象池容量与迁移范围。
  - [ ] 将 `realtime/gateway` 改为运行期延迟解析缓存路由，明确区分 `memory` 无远程缓存模式（返回 `nil` 或显式 `Enabled()` 能力接口）与 Redis 分布式模式，补充多副本 WS 票据与单机 `memory` 模式双回归测试。

---

## 已完成清单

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
  - Web 前端此前在 [web/src/features/shares/ShareModal.tsx](../../../web/src/features/shares/ShareModal.tsx)、[web/src/lib/api/shares.ts](../../../web/src/lib/api/shares.ts)、[web/src/lib/api/types.ts](../../../web/src/lib/api/types.ts) 与 [web/src/features/shares/ShareLandingPage.tsx](../../../web/src/features/shares/ShareLandingPage.tsx) 中使用了漂移值 `preview_download` 与 `authenticated`，同时有效分享列表直接拼接了原始英文 `{link.accessScope} · {link.viewCount ?? 0} views`。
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
  - [x] 回归测试以 4.5:1 为下限，覆盖明暗主题及打印样式中的卡片、弹出层和背景。[主题样式](../../../web/src/index.css) · [对比度测试](../../../web/src/theme-tokens.test.ts)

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
