# 卷 01：全仓现状实证审计与五档处置台账

[← 返回计划总纲](README.md) · [下一卷：Agent 认知与文档治理 →](02-agent-cognition-and-doc-governance.md)

本卷以 `Kanri` 当前代码树为唯一事实源，结合 `project-dokidoki` 的微内核扩展治理、前端跨宿主分层与器物交互标准，对全仓六个子工程开展逐层取证审计。每一审计项均按五档标准定性：

- **Keep（保留）**：边界干净、契约清晰、测试完备，保持现有设计不动；
- **Supplement（补强）**：方向合理但缺少关键守卫、说明书、可观测面或局部机制；
- **Local Refactor（局部重构）**：对外契约基本稳定，内部出现巨型文件、职责混杂或双轨冗余，需在模块内拆包解耦；
- **Redesign（架构重塑）**：底层分层缺失、模板拼贴严重或契约机制结构性失衡，局部打补丁只会加深债台，需重划分层底座；
- **Panoramic Reserve（全景预留）**：明确接口边界与激活触发条件，当前阶段不建空壳目录。

## 一、全仓高危体积与耦合热点实测榜单

以下为代码树实测体积异常的典型“上帝文件”与集中式瓶颈（均已排除机器生成文件与测试文件）：

| 子工程 | 真实文件路径 | 实测体积 | 暴露的结构性病灶 |
|---|---|---|---|
| `console/` | `console/src/lib/admin-api.ts` | **175,523 B** | 在已有 728 KB `api-generated.d.ts` 的情况下，仍手写上百个影子接口与请求包装函数，成为跨端 DTO 漂移温床 |
| `console/` | `console/src/locales/{ja,ko,zh-Hant,zh-Hans,en}.json` | **232 KB ~ 274 KB / 语种** | 五语种词条堆在 5 个巨型单文件（合计 **1.24 MB**），未按业务域切分按需加载 |
| `web/` | `web/src/index.css` | **118,453 B** | 118 KB 单体全局样式表，混放 `leafwiki` 遗留 HSL 变量、Shadcn 兼容层、编辑器补丁与组件特判样式 |
| `console/` | `console/src/features/users/index.tsx` | **102,901 B** | 单个页面组件塞入搜索状态机、表格列、新建弹窗、重置密码、软硬删除与批量编排逻辑 |
| `backend/` | `backend/extensions/domains/library/spaces/internal/httpapi/handler.go` | **101,558 B** | 单一 HTTP Handler 承载空间、目录树、版本、移动复制、流式归档、双链、模板、蓝图与导入路由 |
| `console/` | `console/src/features/compliance/index.tsx` | **96,773 B** | 合规、法定保留、WORM、密级审计与签名报表导出揉成近百 KB 单文件 |
| `backend/` | `backend/extensions/domains/library/spaces/internal/store/store.go` | **96,340 B** | 与同目录 `mutations.go`（71.3 KB）、`sync_engine.go`（51.0 KB）、`batch_zip.go`（44.4 KB）、`imports.go`（40.1 KB）合计 **>400 KB** 挤在同一扩展叶 |
| `web/` | `web/src/locales/{ja,ko,zh-Hans,zh-Hant,en}/kanri.json` | **90 KB ~ 110 KB / 语种** | 全站词条集中大包（合计 **488 KB**），缺少领域级词条自治 |
| `web/` | `web/src/features/workspace/FolderView.tsx` | **85,151 B** | 目录列表、网格缩略图、拖拽预检、批量操作、新建模板、右键动作与排序状态全部耦合在单组件 |
| `console/` | `console/src/features/storage/mobility-panel.tsx` | **83,969 B** | 多存储迁移状态机、表单向导、进度轮询与回滚控制堆于单文件（且目录旁混放 46 KB PNG 测试截图） |
| `console/` | `console/src/features/system/diagnostics-panel.tsx` | **79,135 B** | 探针、备份、队列治理与诊断面板单体膨胀 |
| `web/` | `web/src/features/workspace/DocumentView.tsx` | **77,168 B** | 阅读舞台、双模编辑器调度、Yjs 协同句柄、签出锁、审批提交、导出、大纲与反向链接全塞在一处 |
| `desktop-win/` | `desktop-win/internal/engine/engine.go` | **76,957 B** | 跨平台同步规划、三阶段提交、冲突恢复、CFAPI 按需水合与 Windows Hello 缓存耦合在同一结构体大文件 |
| `backend/` | `backend/extensions/domains/site/runtimeconfig/internal/http/handler.go` | **75,619 B** | 中心化硬编码全站各业务域运行配置 HTTP 读写校验，新增业务配置时被迫反复修改该中心热点 |
| `web/` | `web/src/features/settings/SettingsPage.tsx` / `SpaceSettingsPage.tsx` | **72.1 KB / 69.7 KB** | 个人设置与空间设置各自堆积十余个配置子卡片与异步副作用 |
| `web/` | `web/src/lib/api/types.ts` & `storage.ts` | **26.1 KB & 29.1 KB** | 手写前端影子 DTO（含对 `PublicSiteConfig` 的 `Omit` 覆写补丁），绕过 `generated.d.ts` 编译期强约束 |

## 二、分领域实证审计与五档处置矩阵

### 1. Agent 认知工程与全仓文档治理

| 审计维度 | 代码树实证现状 | 处置定性 | 目标演进方向（详见卷 02） |
|---|---|---|---|
| `.agents/skills/` 通用与心性分层 | 原有通用技能停留在 2026-12-21 快照，缺失 `creator-craft-ethos`、`frontend-system-composition` 与 `vector-icon-choreography.md`，部分规则仍带生硬禁令词 | **Redesign**（本轮已完成落地） | 100% 无损同步 `project-dokidoki` 31 项通用/心性/风格技能（35 份文件），并将顶层推演升级为双仓能力严格超集 |
| `.agents/skills/kanri-*` 仓内工作流 | 原仅 7 个粗粒度合并技能，缺少 `http-leaf-readme-skeleton.md` 与 `project_plan/` 专题规程 | **Redesign**（本轮已完成落地） | 解耦重塑为对标 `dokidoki-*` 的 **13 项单场域工作流技能**（总计 44 项技能对齐） |
| 根级自动激活与多工作区 `AGENTS.md` | 原 `/AGENTS.md` 被 `.gitignore` 忽略且依赖 `.agents/templates/AGENTS.md` 模板派生，`web/`、`console/`、`desktop-win/` 无工作区 `AGENTS.md` 与 `docs/` | **Redesign**（本轮已完成落地） | 清退 `.agents/templates/` 模板机制，改为根级与三大客户端 `AGENTS.md` 直接版本化跟踪并自动激活，升级 `governance.mjs` 纳管多工作区文档与 `project_plan/*` |
| 后端扩展叶就近说明书（Leaf `README.md`） | `backend/extensions/` 下除总 `README.md` 外，**40+ 个扩展叶目前为 0 份叶级 `README.md`**，缺少 `TestContextSyncFacets` 四方 AST 对账 | **Supplement** | 引入 `TestContextSyncFacets` 守卫，按双资产骨架分批补齐全部 HTTP / Stream 扩展叶 `README.md` 及 `domain-catalog.md`、`configuration.md` |

### 2. 后端微内核、多存储与测试工程（`backend/`）

| 审计维度 | 代码树实证现状 | 处置定性 | 目标演进方向（详见卷 03） |
|---|---|---|---|
| `kernel/` 与 `contracts/` 三模块拓扑 | `kernel` 纯标准库生命周期与 DAG、`contracts` 窄接口、`extcatalog` 具名静态绑定与 35 个 `tests/arch` 守卫扎实可靠 | **Keep** | 保持三模块单向无环边界与 `CGO_ENABLED=0` 五二进制静态交付体系 |
| `system/storage` 异构多存储与在线迁移 | 已支持十驱动、`topology.json` v2、`blobGroups`、`datastoreGroups`、写围栏在线迁移与 3-2-1 加密备份 | **Local Refactor** | 零配置启动将 `jobs` 角色从复用 `data.db` 演进为独立第四库 `jobs.db`（消除后台队列租约心跳与在线写事务争抢 SQLite 单写锁） |
| `domains/library/spaces` 超级上帝叶 | 单叶 >450 KB，混杂空间目录树/版本内核、双向链接图谱、模板与空间蓝图、外部知识库导入、批量流式 ZIP 与容量快照 | **Redesign** | 保持 `domains/library/spaces` 专注空间、节点树与原子修订核心，将**知识图谱双链（`library/links`）**、**模板与蓝图（`library/templates`）**、**外部知识库导入（`library/imports`）**拆分为独立自治兄弟叶，经窄端口协作 |
| `domains/site/runtimeconfig` 75KB Handler | `handler.go` 集中硬编码多域配置读写映射，每加一个业务配置都要改中心叶 | **Local Refactor** | 推进基于 `runtimecfg.schemas@1` 被动贡献槽的声明式校验、脱敏与公开投影机制，为 `runtimeconfig` 彻底瘦身 |
| 验证门禁与外置重库耦合（`testgate` / `devgo`） | `make race` 硬编码报错要求 `KANRI_TEST_MONGODB_URI`，`make verify` 依赖外部 MongoDB 8.0 副本集、本地 `mongod` 与 PostgreSQL | **Redesign** | 对标 `project-dokidoki`：核心 `make verify`、`make race` 与删叶冷构建统一在**零 Docker 纯 Go SQLite** 上全量秒级通过；外置 PostgreSQL / MongoDB 独立为按构建标签/参数触发的适配器门禁 |
| 聚合 OpenAPI 产物落位 | `extensions/catalog/serverfull/openapi.generated.json`（700+ KB）直接跟踪在源码树，多分支改接口必发生巨型 JSON 冲突 | **Local Refactor** | 演进为生成至 `backend/.cache/final-openapi.yaml`（Git 忽略）并由 `surface-lock.json` 锁定兼容基线、前端通过统一 `sync:openapi` 脚本派生 |

### 3. Web 知识工作区与文档生产力（`web/`）

| 审计维度 | 代码树实证现状 | 处置定性 | 目标演进方向（详见卷 04、卷 05） |
|---|---|---|---|
| 工程分层与上游 `leafwiki` 遗产 | 单包扁平 `src/`，残留 `LICENSE.upstream`、`components.json` 与 118 KB 单体 `index.css`，无包级边界与 `tests/arch/*` | **Redesign** | 演进为 `web/` 内部单向包分层：`host-ports` ← `contracts-sdk` ← `i18n` ← `design-system` ← `app-shell` ← `domains/*`，配齐 `dependency-cruiser`、Oxlint 与 `tests/arch/*` |
| 首帧主题引导、色彩与五语种字族 | `index.html` 硬编码 `#18181b` 且无 `<head>` 阻塞引导脚本（靠挂载后 `useLayoutEffect` 切 `.dark` 必闪白），无 `:lang()` CJK 字族分流 | **Redesign** | 注入首字节防穿帮内联 CSS + 阻塞式预编译色板脚本；采用 OKLab/OKLCH 语义令牌与五语种 `:lang()` 正统 CJK 字族路由 |
| 传输层与状态管理 | `lib/api/types.ts` 残留 26 KB 手写影子 DTO；`App.tsx` 串行瀑布流拉取会话与空间；18 个 Zustand store 部分混存服务端缓存数据 | **Local Refactor** | 全面由 OpenAPI 派生类型清退 `types.ts` 影子定义；服务端状态统一收拢至 `@tanstack/react-query` 并行预取与 SWR 保活刷新 |
| 巨型业务视图与中层空间编排 | `FolderView`（85 KB）、`DocumentView`（77 KB）、`SettingsPage`（72 KB）单体膨胀；缺少 `AsyncStage`、`MorphSwap`、`FluidCollection` 与卡片焦点礼让 | **Redesign** | 建立中层组合原语（复合插槽卡片、主链接 `::after` 热区铺满与子热区焦点礼让、120ms 防频闪第 0 帧骨架接棒、`ViewTransition` 列表重排、实心按钮触底收影与非遮挡加载态） |
| 可视化优先双模编辑器（Markdown / 表格 / 配置） | 已具备 Tiptap、CSV 网格与 JSON/YAML/TOML/ENV/Ignore 可视化组件，但双套 30KB 工具栏割裂、Yjs 仅绑源码态、切换生硬 | **Local Refactor** | 统一 `UnifiedEditorShell` 复合插槽外壳（可视化默认态 + `MorphSwap` 无损源码热切 + 统一附件 CAS 占位上传 + 明确可视化/Yjs 协同会话协议） |
| 1C1G Office 预览与外置编辑降级 | 新 `@silurus/ooxml` Canvas 预览器（`Word/Excel/SlideCanvasViewer`）与旧 DOM/表格预览器（`OfficeDocumentViewer`、`SpreadsheetPreviewViewer`、`PresentationSlideViewer`）并存冗余 | **Local Refactor** | 收敛至 `@silurus/ooxml` 高保真单核 + 受控安全光栅化回退，清退旧重复预览组件，打磨外置 OnlyOffice 离线/熔断原位横幅与自动重连体验 |
| GitHub 生态资料仓体验 | 目录页偏传统网盘列表，缺少目录下方自动渲染同级 `README.md` 导览、快速路径面包屑跳查、键盘 `t` 文件快搜与提交说明式修订摘要 | **Supplement** | 强化 GitHub 灵感的资料库体验：目录视图内联渲染 `README.md` 看板、键盘流文件查找器、批次修订说明（Commit Message）与差异时间线 |

### 4. 管理控制台（`console/`）

| 审计维度 | 代码树实证现状 | 处置定性 | 目标演进方向（详见卷 06） |
|---|---|---|---|
| 上游 `shadcn-admin` 模板遗产与 `admin-api.ts` | 残留 `LICENSE.upstream`、`netlify.toml`、`cz.yaml`；`admin-api.ts` 单文件 **175.5 KB** 手写影子 DTO；混用 `axios`；源码目录混塞 PNG 截图 | **Redesign** | 清退模板残留文件与 `axios`，以 OpenAPI 强类型 SDK 彻底取代 `175.5 KB admin-api.ts` 手写 DTO，将视觉回归基准图迁出 `src/` |
| 模块边界、百 KB 单体页与 1.24MB 词包 | `users`（103 KB）、`compliance`（97 KB）、`mobility-panel`（84 KB）等巨型页直连全局；单语种 JSON 高达 274 KB | **Redesign** | 建立 `ui/ <- sdk/ <- platform/ <- domains/` 显式单向分层与 `tests/arch/*` 守卫，按治理域拆分页面子模块与按需加载的领域 `locales/` |
| 工作台视觉与 Step-Up 高敏交互 | 标准 Shadcn 细框线卡片堆叠，首屏无防闪白脚本；高敏 `ElevatedBearerBar` 跑在纯前端内存态 | **Local Refactor** | 落地零色度五层实心表面明度阶梯、首帧零闪白引导、`tabular-nums` 对齐，并评估可选同源薄代理加密承载高敏提权通道 |

### 5. 桌面同步端、CLI 与交付工程（`desktop-win/` · `cli/` · `deploy/` · `.github/`）

| 审计维度 | 代码树实证现状 | 处置定性 | 目标演进方向（详见卷 07） |
|---|---|---|---|
| `desktop-win/internal/engine`（77 KB） | 跨平台 CAS 增量规划/三阶段提交与 Windows CFAPI / Windows Hello 逻辑揉在单一 `engine.go` 中 | **Local Refactor** | 拆分为纯平台无关同步状态机子包（`plan / pull / push / conflict / rollback`）与 `HostIntegrationPort` 窄接口（Win32/CFAPI 实现独立挂载） |
| 多端 Go HTTP 客户端契约同步 | `desktop-win/internal/api/client.go`（28.7 KB）与 `cli/internal/client/client.go`（8.3 KB）各自手写重复 REST DTO | **Local Refactor** | 建立基于聚合 OpenAPI 派生的共享或自动校验传输结构，消除同步端/CLI 与服务端字段静默漂移 |
| GitHub Actions CI 与 WSL 开发流 | `.github/workflows/` 仅有 `backend.yml` 与重型 `release.yml`，缺少 `web/`、`console/`、`desktop-win/` 独立路径 PR 快速门禁 | **Supplement** | 增补按路径精确触发的 `web.yml`、`console.yml`、`desktop-win.yml` PR 门禁（含契约零漂移、架构守卫与浏览器测试）；优化 WSL 无 Docker Desktop 下的卷与缓存配置 |
| 跨平台 macOS / Linux 桌面同步守护进程 | 目前仅交付 `desktop-win/`，macOS FSEvents / FileProvider 与 Linux fanotify 尚无真实消费需求 | **Panoramic Reserve** | 在拆净跨平台 Go 同步内核接口后保留清晰宿主端口定义，现阶段不预建空的 `desktop-mac/` 或 `desktop-linux/` 空壳目录 |
