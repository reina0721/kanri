# Kanri 后端功能清单（已实现）

> 架构基线：纯 Go 1.27 (`CGO_ENABLED=0`) 四象限零跨叶耦合内核 + MongoDB 8.0 副本集快照事务 + 可插拔对象存储（Local / S3 / R2 / MinIO）+ 5 语种（`en`, `zh-Hans`, `zh-Hant`, `ja`, `ko`）全量校验 + OpenAPI 3.1（138 个接口）。

---

## 1. 身份认证、账号与会话安全 (`domains/identity/*`)

- [x] **首启初始化引导 (`POST /api/v1/auth/bootstrap`)**：空库状态下一次性创建首位 `super_admin` 账号并下发登录会话，二次调用永久返回 `409 Conflict`。
- [x] **员工账号后台创建 (`POST /api/v1/admin/users`)**：管理员直接创建公司员工账号与初始密码，无需依赖公开注册。
- [x] **账号登录/登出/会话管理**：Argon2id 密码哈希、单 Cookie (`kanri_session`, `HttpOnly`, `Secure`, `SameSite=Lax`)、写请求 CSRF Origin 校验、多设备会话查询与注销、密码修改与重置、账号停用与清理生命周期。
- [x] **二次验证与邀请体系 (`verification`, `invitations`)**：TOTP / 邮箱验证码 / Magic Link 验证流程，以及可控邀请码签发与核销。
- [x] **细粒度作用域个人访问令牌 (`pats`)**：签发 `kr_pat_` 前缀 PAT，支持 10 项最小权限作用域（`profile:read`, `spaces:read`, `files:preview`, `files:download`, `files:write`, `files:delete`, `history:restore`, `sync:pull`, `sync:push`, `acl:manage`），PAT 强制不继承平台超管 ACL 豁免权。
- [x] **控制台角色与路径权限 (`rbac`)**：内置 `super_admin` (`*`) 通配角色与自定义后台管理角色，严格隔离控制台治理权与资料库业务 ACL。
- [x] **员工目录与偏好设置 (`profiles`)**：精简版企业员工名片（姓名、头像、职位、部门）、用户名保留、界面语言/编辑器偏好持久化与热缓存。

## 2. 组织架构与多级团队 (`domains/org/teams`)

- [x] **多级部门/项目组树 (`POST/GET/PATCH/DELETE /api/v1/admin/teams`, `/api/v1/teams`)**：支持任意深度上下级部门与跨部门项目组，内置成环检测与 `ancestorTeamIds` 级联维护。
- [x] **成员管理与团队管理员自管理 (`/api/v1/teams/{teamId}/members`)**：批量增删成员、设定 `member` / `manager` 角色，支持部门管理员自助管理本组人员。
- [x] **递归归属缓存与全局纪元 (`teams.membership@1`)**：一次解析用户直属及所有上级部门 ID 集合；任何组织架构或成员变动自动原子递增 `MembershipEpoch`，秒级触发 ACL 缓存与桌面端权限失效。
- [x] **员工离职/注销联动清理 (`accounts.cleanup@1`)**：账号清理时自动移出所有团队并刷新成员纪元。

## 3. 内容寻址存储与隔离流媒体闸口 (`domains/storage/blobs`)

- [x] **SHA-256 内容寻址存储 (CAS)**：对象键 `blobs/<h[:2]>/<h[2:4]>/<h>`，跨空间、跨版本、跨桌面同步天然去重秒传。
- [x] **批量去重预检 (`POST /api/v1/storage/blobs/check`)**：上传前批量核验本地 SHA-256 列表，已存在文件零流量跳过。
- [x] **单文件直传与大文件分片上传 (`/api/v1/storage/uploads*`)**：创建上传会话、分片签名、完成合并时强制校验真实字节 SHA-256 与文件大小防篡改，支持取消中止。
- [x] **物理隔离的在线预览闸口 (`GET /api/v1/storage/preview/{token}`) 与下载闸口 (`GET /api/v1/storage/download/{token}`)**:
  - 预览 Token 与下载 Token 携带独立的 HMAC-SHA256 `action` 声明，跨路由重放直接返回 `403 Forbidden`。
  - 预览流强制输出 `Content-Disposition: inline` + `Cache-Control: private, no-store, max-age=0` + `X-Content-Type-Options: nosniff`。
  - 下载流输出 `Content-Disposition: attachment` + 强 `ETag` + `Range` 断点续传。
- [x] **两阶段孤儿对象垃圾回收 (`blobs.gc-sweep`)**：通过 `blobs.uses@1` 汇聚全库活跃节点及历史版本引用，先标记 `gcPendingAt` 经过安全冷静期（默认 7 天）再物理回收，杜绝误删正在引用的文件。

## 4. 高度自由的细粒度 ACL 权限引擎 (`domains/access/acl`)

- [x] **12 项原子能力**：`browse`（可见/列目录）、`preview`（在线预览）、`download`（下载与桌面拉取）、`create`（新建/追加上传）、`edit`（修改覆盖）、`rename_move`（重命名/移动）、`delete`（移入回收站）、`history_view`（查看历史）、`history_restore`（恢复版本/回收站）、`sync_push`（桌面端同步推送）、`share`（创建分享）、`manage_acl`（委派管理该节点权限）。
- [x] **7 套内置友好权限模板 + 企业自定义模板 (`/api/v1/acl/presets`)**：`hidden`（完全不可见）、`online_viewer`（仅在线看禁下载）、`reader`（浏览+下载）、`contributor_append`（仅上传新资料禁删改）、`editor`（在线编辑整理）、`sync_editor`（可删除+桌面同步）、`manager`（目录管理员），支持管理员新建/编辑/删除自定义模板。
- [x] **三维粒度绑定**：任意空间根、任意子目录、甚至单个文件，均可按 `user`（个人）、`team`（部门/项目组，自动覆盖子部门）、`all_users`（全体成员）任意组合授权或拒绝。
- [x] **继承链路 + 显式拒绝优先 + 阻断继承 + 隐式路径穿越**：
  - 显式 `deny` 永远覆盖同级或上级 `allow`。
  - 任意目录/文件可设置 `inheritParent: false`（阻断继承），一键隔离机密子目录。
  - 深层单文件授权自动为其祖先目录赋予 `traverseOnly: true`（仅允许穿过路径定位到该文件，绝不泄露同级其他兄弟文件）。
  - 无权可见的空间/目录/文件统一返回 `404 Not Found`，零存在性泄露。
- [x] **权限解释诊断 (`GET /api/v1/spaces/{spaceId}/acl/effective`)**：完整返回最终有效能力集、命中的允许/拒绝规则来源以及阻断继承的祖先节点，彻底消除“为什么我看不见/改不了”的排查黑盒。
- [x] **员工跨空间权限审计与一键离职清权 (`GET/DELETE /api/v1/admin/users/{accountId}/acl-audit`) & 实时推送 (`space.acl_changed`)**。

## 5. 资料空间、版本秩序、回收站与分享 (`domains/library/spaces`)

- [x] **资料空间管理 (`/api/v1/spaces*`, `/api/v1/admin/spaces`)**：创建/更新/归档空间，支持空间级最大文件限制、回收站保留天数、在线水印开关与模板。
- [x] **稳定 ID 目录树与跨平台命名安全**：每个目录/文件分配不可变 UUIDv7 `nodeId` 与 `ancestorIds`；强制拦截 Windows 非法字符与保留设备名（`CON`, `NUL`, `COM1` 等）及同级大小写冲突（`Guide.md` 与 `guide.md`）。
- [x] **防误覆写的“仅上传”与在线文本编辑乐观锁**：
  - `POST /files` 遇到同名文件强制返回 `409 Conflict`，确保只有 `create` 权限的用户无法覆盖已有资料。
  - `PUT /nodes/{nodeId}/content` 支持在线直接保存文本/Markdown 或绑定已上传 Blob，强制校验 `baseVersionNo` 乐观锁，并发冲突返回 `409` 及最新版本号。
- [x] **完整版本历史、行级文本 Diff 与无损恢复 (`/versions`, `/versions/diff`, `/versions/{versionNo}/restore`)**：每次编辑/上传/同步自动生成不可变版本与全局 `spaceRevision`；恢复任意旧版本时生成新版本号，永不抹除历史轨迹。
- [x] **防误删软删除回收站与自动清理 (`/trash`, `/trash/{nodeId}/restore`, `spaces.trash-purge`)**：删除操作默认移入回收站并保留原路径，一键还原；后台定时任务按空间保留期自动永久清理过期项并清理其附属 ACL。
- [x] **受控分享链接 (`/shares`, `/api/v1/shares/{token}/access`)**：支持 `preview_only`（仅在线预览）与 `preview_and_download` 模式、内部/公开范围、访问密码（bcrypt）、过期时间与最大访问次数限制。
- [x] **目录内搜索、面包屑导航与个人收藏夹 (`/search`, `/breadcrumbs`, `/me/bookmarks`)**。

## 6. Windows 桌面文件夹增量同步协议 (`domains/sync/desktop`)

- [x] **桌面设备注册、游标持久化与远程解绑/吊销 (`/api/v1/sync/clients*`, `/api/v1/admin/sync/clients*`)**：支持员工自解绑及管理员后台强制远程吊销丢失/离职电脑，吊销后携带该 `clientId` 的请求立即被拒 (`401`)。
- [x] **严格受 ACL 过滤的树清单拉取 (`GET /api/v1/spaces/{spaceId}/sync/manifest`)**：分页拉取干净目录基线；**强制剔除仅有 `preview` 无 `download` 的机密文件**，确保桌面同步永远无法绕过“仅在线浏览禁下载”策略。
- [x] **增量变更拉取与权限纪元感知 (`GET /api/v1/spaces/{spaceId}/sync/changes`)**：基于 `sinceRevision` 与 `aclEpoch` 拉取增量，一旦权限变更即返回 `aclChanged: true` + `fullResyncRequired: true` 通知客户端清理被收回权限的本地副本。
- [x] **变更预演与自动签发缺失块上传凭证 (`POST /api/v1/spaces/{spaceId}/sync/plan`)**：在不修改任何数据的前提下完成命名校验、逐路径 `sync_push` + 操作权限校验、版本冲突检测、CAS 去重，并仅为服务端缺失的 SHA-256 自动签发 `uploadGrants`，持久化带 TTL 的 `planId`。
- [x] **单事务原子批量提交与 4 种冲突策略 (`POST /api/v1/spaces/{spaceId}/sync/commit`)**：整批文件夹/文件变更在单次 MongoDB Snapshot Transaction 中原子落库生成唯一干净 `spaceRevision`，支持 `abort`、`skip_conflicts`、`overwrite_remote`、`keep_renamed`。
- [x] **同步批次历史与整批一键撤回 (`GET .../sync/batches`, `POST .../sync/batches/{batchId}/rollback`)**：每次桌面同步生成可审计批次记录，发现同步错了目录可一键整批无损回滚。

## 7. 运维基础设施、实时推送与工程门禁

- [x] **5 个独立可执行产物 (`cmd/*`) + 6 个静态编译 Profile (`extensions/catalog/*`)**：`server`、`realtime-gateway`、`async-worker`、`data-maintenance`、`system-updater` + `minimal` 基线。
- [x] **站点治理与可观测性 (`site/*`, `realtime/gateway`)**：健康/就绪探针 (`/healthz`, `/readyz`)、动态运行时配置、结构化审计日志查询、密钥管理、热更新发布监督器、SSE/WS 实时推送。
- [x] **44 项静态架构门禁 + 物理删叶冷编译证明 + MongoDB 8.0 端到端集成测试**：`tests/arch/*`（含 `TestSyncDesktopPhysicalRemoval`）、`tests/compat/kanri_e2e_test.go`。
