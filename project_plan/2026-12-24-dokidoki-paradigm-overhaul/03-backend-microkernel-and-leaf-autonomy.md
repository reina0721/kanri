# 卷 03：后端微内核深水区解耦、上帝叶裂变与零外库验证

[← 上一卷：Agent 认知与文档治理](02-agent-cognition-and-doc-governance.md) · [返回总纲](README.md) · [下一卷：`web/` 知识工作区底座重塑 →](04-web-workspace-architecture-and-craft.md)

Kanri 的后端（`backend/`）已经具备扎实的 `kernel` ← `contracts` ← `extensions` 三模块微内核骨架、十驱动异构多存储拓扑与 35 项 `tests/arch` 静态守卫，无需推倒重写核心微内核。然而，对标 `project-dokidoki` 108 叶自治生态的成熟度，当前后端存在四处显著阻碍高并发演进与日常研发心流的结构性瓶颈。本卷给出逐项根治方案。

## 一、`domains/library/spaces`（>450 KB）超级上帝叶职责裂变

### 1. 现状代码病灶

`backend/extensions/domains/library/spaces/` 单叶累计承载超过 450 KB 业务与持久化源码：
- `internal/httpapi/handler.go`：**101,558 B**（单一 HTTP 适配文件承载数十条异构路由）
- `internal/store/store.go`：**96,340 B**
- `internal/store/mutations.go`：**71,304 B**
- `internal/store/sync_engine.go`：**50,965 B**
- `internal/store/batch_zip.go`：**44,449 B**
- `internal/store/imports.go`：**40,127 B**

该扩展叶违背了 `Fractal Autonomy（分形自治，拒绝上帝文件）` 与按**变更轴（Axis of Change）**划界的核心原则：将核心文件系统状态机（空间、目录树、UUIDv7 节点、单调 `revision`、CAS 版本快照、回收站）与知识图谱双链（`kb_node_links`）、文档模板与空间蓝图、外部知识库导入（Confluence / Notion / Markdown ZIP）、流式归档下载及每日容量快照绑死在同一编译与事务边界内。任何一个外围导入格式或模板字段改动，都会污染核心目录树仓储并触发全叶重测。

### 2. 四叶自治裂变拓扑与无环依赖设计

保持对外 `/api/v1/spaces/...` REST URL 路径与 JSON 响应信封 **100% 向下兼容**，将原上帝叶拆分为一个瘦身后的核心叶 + 三个独立自治兄弟扩展叶：

```mermaid
flowchart TB
    Imports["domains/library/imports\n外部知识库导入（ZIP / Confluence / Notion 异步解析与入库）"]
    Templates["domains/library/templates\n文档模板与空间预设蓝图（目录骨架 / 默认 ACL / 水印）"]
    Links["domains/library/links\n[[Wiki]] 与 kanri-node:// 双向链接图谱索引及反向链接查询"]
    Spaces["domains/library/spaces（瘦身核心）\n空间生命周期 · UUIDv7 节点树 · 原子 revision · 版本历史 · 回收站"]
    Outbox["platform/domainevents\ndomain_outbox_events 持久事件发件箱"]

    Imports -->|"spaces.batch-committer@1\n+ spaces.node-lookup@1"| Spaces
    Templates -->|"spaces.blueprint-applier@1\n+ spaces.version-writer@1"| Spaces
    Spaces -->|"投递 node.created / updated /\nmoved / renamed / deleted"| Outbox
    Outbox -->|"domainevents.listeners@1\n异步/准实时更新 kb_node_links"| Links
    Links -->|"spaces.node-lookup@1 +\nacl.evaluator@1（过滤无 browse 权限反向链接）"| Spaces
```

1. **核心叶 `domains/library/spaces` 内部分形拆包**：
   - 将瘦身后的核心叶内部按职责拆分为清晰子包：`internal/tree`（目录树与祖先链）、`internal/revision`（原子修订与版本快照）、`internal/trash`（软删除与恢复）、`internal/archive`（ACL/DLP 逐文件校验流式 ZIP 导出）、`internal/syncport`（面向 `sync/desktop` 的增量游标与批次提交端口）、`internal/httpapi/{spaces,nodes,versions,batches,archives}.go`（单文件控制在 15 KB 以内）。
2. **`domains/library/links`（知识图谱双链叶）**：
   - 独立接管 `kb_node_links` 表归属描述符（`storage.descriptors@1`）；
   - 通过订阅 `domainevents.listeners@1`（或同步写后钩子槽）增量解析 Markdown 文档中的 `[[Page]]` 与 `kanri-node://` 引用，查询反向链接时经 `spaces.node-lookup@1` 与 `acl.evaluator@1.EvaluateBatch` 实时剥离调用方无 `browse` 权限的源节点；物理删除 `domains/library/links` 后核心文件库仍可独立编译运行。
3. **`domains/library/templates`（文档模板与空间蓝图叶）**：
   - 独立持有全局与空间级模板表，通过窄端口 `spaces.version-writer@1` 与 `acl.policy-applier@1` 实例化文档或初始化空间目录蓝图。
4. **`domains/library/imports`（外部知识库导入叶）**：
   - 独立持有异步导入任务表与格式解析器（Markdown 归档、Confluence 导出包、Notion 导出包），统一调用 `blobs` CAS 写入端口与 `spaces` 批次提交端口落盘，彻底迁出 `spaces/internal/store/imports.go`（40.1 KB）。

## 二、`domains/site/runtimeconfig`（75.6 KB）去中心化 Schema 投影重构

- **现状症结**：`site/runtimeconfig/internal/http/handler.go` 长达 75.6 KB，中心化手写了全站十余个命名空间的字段合并、默认值回填、敏感字段掩码（`***`）与 `GET /api/v1/site/config` 投影转换。
- **重构设计（被动贡献槽驱动）**：
  - 对标 `project-dokidoki` 的 `runtimecfg.schemas@1` + `system/controlconfig` 模式：各业务域在各自叶内向被动插槽 `runtimecfg.schemas@1` 贡献强类型配置描述符（含命名空间键、JSON Schema / 校验闭包、`secret` 信封加密字段标记、热更新广播回调及可选的 `PublicProjector` 公开站点投影函数）；
  - `site/runtimeconfig` 退化为纯粹的通用配置注册表引擎、版本乐观锁持久化与统一管理端 CRUD 网关，新增业务扩展配置不再需要触碰 `runtimeconfig` 中心代码。

## 三、零配置四库物理隔离（将 `jobs` 从 `data.db` 剥离至独立 `jobs.db`）

- **物理因果**：当前零配置启动下，`topology.json` 默认建立 `config.db`、`data.db`、`audit.db` 三份 SQLite 数据库，`jobs` 角色（后台任务队列、租约心跳续期、死信重试与定时清扫）默认复用 `data.db`。尽管开启了 WAL 模式，SQLite 在同一时刻仍仅允许**单一写事务（Single Writer）**；当 `async-worker` 或内置调度器高频刷新作业租约心跳与进度检查点时，会直接与高频在线目录提交、文档保存、Yjs 归档争抢 `data.db` 写锁（`SQLITE_BUSY` 尾延迟毛刺）。
- **演进与平滑兼容方案**：
  - 对标 `project-dokidoki` 四库物理隔离模型：全新初始化实例在 `<dataDir>/topology.json` 中默认配置四份独立纯 Go WAL SQLite——`config.db`（控制面）、`data.db`（核心业务数据）、`jobs.db`（异步队列与调度检查点）、`audit.db`（防篡改哈希链审计）；
  - **存量无缝兼容**：对已存在 `topology.json` 且显式将 `jobs` 指向 `sqlite-data` 的存量节点保持兼容运行，同时在控制台 `/storage` 提供一键无停机将 `jobs` 角色热切至独立 `jobs.db` 或外部 PostgreSQL / Redis 驱动的引导提示。

## 四、核心验证门禁与外置重型数据库彻底解耦（零 Docker 秒级 `verify` / `race`）

### 1. 现状研发摩擦

在当前 `backend/tools/devgo/tasks.go` 与 `backend/tools/testgate/main.go` 中：
- 运行 `make race` 第一行即强制校验 `KANRI_TEST_MONGODB_URI` 环境变量，未部署外部 MongoDB 8.0 副本集时直接退出报错；
- 运行 `make verify` 需要同时准备外部 MongoDB 8.0 副本集、宿主机 `PATH` 上的 `mongod` 可执行文件及可写的 `KANRI_TEST_POSTGRES_DSN` 库。这导致开发者或 Agent 在纯 Linux / WSL 环境下无法零依赖完成全量核心逻辑与并发竞态终验。

### 2. 对标 `project-dokidoki` 的双轨分层门禁重构

- **第一轨：零外库纯 Go SQLite 核心全量门禁（默认日常与每次合流必跑）**：
  - 改造 `tests/support` 与 `tests/compat` 存储夹具工厂：默认全部基于内存或 `t.TempDir()` 纯 Go WAL SQLite 运行全套 40+ 扩展叶业务单测、跨叶装配契约、多存储路由切换模拟（SQLite 多实例池间在线迁移与写围栏完整可测）以及 `-race` 并发竞态检测；
  - 使 `make verify` 与 `make race` 在**零 Docker、零外置数据库进程**下即可 100% 跑通且保持零 `skip` 门禁（`verifyMode` 严查意外跳过）。
- **第二轨：显式外置引擎适配器与灾备实测门禁（触碰驱动层或 CI 矩阵按需触发）**：
  - 在 `tools/devgo/tasks.go` 与 `backend/Makefile` 中成对登记显式适配器目标（如外置 PostgreSQL 适配器验证目标、MongoDB 副本集与 `recoverydrill` 验证目标，以及 `tests/archcold` 物理删叶冷构建目标），同步通过 `TestToolingAndCommandLiveness` 校验；
  - 仅在修改 `integrations/datastoresql`、`integrations/datastoredoc`、跨引擎迁移底层游标或发版流水线时拉起对应 `compose.dev.yaml` 容器实测。

## 五、聚合契约移入 `.cache/` 与 `TestContextSyncFacets` 四方 AST 守卫

1. **消除 728 KB 跟踪态 OpenAPI 合并热点**：
   - 将聚合 OpenAPI 产物从 Git 跟踪路径 `backend/extensions/catalog/serverfull/openapi.generated.json` 迁移至工作树本地缓存 `backend/.cache/final-openapi.yaml`（由 `make prepare` / `extcatalog openapi` 自动产出）；
   - Git 仓库内仅跟踪各扩展叶自治的 `openapi.yaml` 源片段与 `backend/docs/specs/surface-lock.json` 兼容性摘要锁，彻底消除多分支并行开发时的十万行 JSON 合并冲突。
2. **落地 `backend/tests/arch/context_sync_facets_test.go`**：
   - 移植并适配 `project-dokidoki` 的 `SyncFacet` 架构，静态对账每一扩展叶的 `extension.json` 路由槽、Go HTTP 结构体与错误码 AST、`internal/locales/en.json`、`openapi.yaml` 与叶级 `README.md`，实现契约、代码与文档的编译期四方闭环。
