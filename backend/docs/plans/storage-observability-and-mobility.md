# Kanri 存储节点可观测与异构数据流转架构研究

Kanri 已在 `system/storage` 与 Console `/storage` 中建立四类物理存储节点（`datastore`、`cache`、`blob`、`pubsub`）的拓扑声明、探活与热切换框架。围绕「单节点对象存储使用量可视化」与「同类型存储节点间克隆复制」两类典型运维诉求，对照底层契约与运行时源码分析现状约束，并将局部诉求升维为面向全存储控制面的可观测与数据流转架构。

## 现状核查与结构约束

对 `contracts/infra/*`、`extensions/system/storage/`、`extensions/domains/storage/blobs/`、`extensions/integrations/{objectstorage,cachestore,pubsub}/` 及 `console/src/features/storage/` 的源码核查揭示五项客观约束：

1. **对象存储缺少物理位置归属与底层统计原语**：
   - [blobs/internal/store/store.go](../../extensions/domains/storage/blobs/internal/store/store.go#L34-L44) 中的 `blobDoc` 未记录 `storeId`，流媒体接口直接按哈希路径读取当前 `roles.blob`。热切换对象存储后，既有文件立即返回 404，且 `resurrectExistingBlob` 仅查数据库会导致假去重秒传。
   - [objectstore/store.go](../../contracts/infra/objectstore/store.go#L96-L109) 缺少 `CopyObject`、批量删除与磁盘/存储桶容量统计原语；上传提交阶段仍需两次读取 `staging/` 流完成校验与转存。
   - [profiles/internal/store/store.go](../../extensions/domains/identity/profiles/internal/store/store.go#L205-L215) 未在 `DomainDescriptor.Needs` 声明 `KindBlob`，用户头像（`avatars/`）脱离 `/storage` 拓扑覆盖、容量统计与 GC 治理。
2. **句柄拦截层与运行期观测不对称**：
   - `system/storage` 仅为 `KindDatastore` 封装了原子切换句柄 `dsHandle` 与 EWMA 延迟包装器 `observedStore`（[registry.go](../../extensions/system/storage/internal/registry/registry.go#L138-L196)、[observed.go](../../extensions/system/storage/internal/registry/observed.go#L27-L154)）；`KindBlob`、`KindCache` 与 `KindPubSub` 无句柄抽象，亦无吞吐、错误率与操作延迟观测。
3. **容量统计局限于全局逻辑账本**：
   - Console `/storage` 的「容量与 GC」页仅汇总全站单一 CAS 逻辑与去重占用，无法下钻到单个物理对象池，也无法发现物理磁盘/存储桶上存在但数据库无记录的幽灵对象或残留分片。
   - 物理节点卡片仅提供「编辑」与「删除」两项操作，拓扑图点击节点仅做连接高亮。
4. **缓存层几乎不承载权威持久化数据**：
   - 会话、ACL、RBAC、PAT、签出锁、Step-Up 2FA 与验证码均权威落库在 `datastore` 并使用进程内 L1 `hotcache` + `realtime.broker@1` 失效广播。`cache.tiered@1` 当前零消费方；`KindCache` 中仅有短生命周期限流计数（`admission.store@1`，失败自动降级本地桶）及 30 秒 WS 票据（`domains/realtime/gateway`，且存在装配期过早求值 `CacheRouter.For` 捕获 `nil` 的既有缺陷，见 [known-issues.md](known-issues.md#iss-030-对象存储缺少位置归属头像脱离拓扑声明且实时网关缓存路由过早求值失效)）。
5. **热切换仅改指针不迁移数据，且多副本拓扑不同步**：
   - `ApplyBindings` 只在目标库预建空表并切换内存句柄，不复制历史记录与对象；写入本地 `topology.json` 后发布的 `storage:topology-changed` 事件当前无任何节点订阅。

## 存储节点使用量可视化架构

对对象存储节点实时执行 `fs.WalkDir` 或全量 `ListObjectsV2` 在百万级对象下会引发页面超时与云厂商 API 费用激增。生产级节点可视化应采用**「实时账本 + 轻量引擎探针 + 定时物理盘点对账」**三层架构，而非页面打开时同步扫盘。

### 三层遥测与对账数据流

```mermaid
flowchart LR
    Hot["实时热层\nblob_placements 账本\nobservedBlobStore 原子计数\nLocal StatFS (O(1))"] --> API["GET /admin/storage/stores/{id}/telemetry"]
    Cold["定时冷层\n后台物理盘点作业\n(blobs/avatars/staging/multipart)"] --> Ledger["store_inventory_snapshots\n(时序快照与账实差异)"]
    Ledger --> API
    API --> UI["Console /storage\n节点卡片水位条 + 拓扑图徽章\nNode Telemetry & Operations Drawer"]
```

### 对象存储节点的五层可视化维度

| 层级 | 展示指标 | 数据来源 | 解决的运维问题 |
| --- | --- | --- | --- |
| 1. 物理水位与健康 | Local 挂载盘总容量/已用/剩余/Kanri 占比；S3/R2 跟踪物理量与管理员配置的软容量预算进度条；EWMA 延迟与熔断器状态（`Closed`/`Open`/`Half-Open`） | Local `statfs`/`GetDiskFreeSpaceEx` + `observedBlobStore` + 软预算配置 | 一眼识别即将写满的磁盘与劣化云存储节点，消除静默写满宕机 |
| 2. 空间成分拆解 | 9 类字节构成：活跃最新版本、历史版本、回收站、待审草稿、预览与缩略图缓存、待 GC 孤儿块、用户头像、残余 `staging`/未完成分片、账外幽灵对象 | `blob_placements` 关联 `blobs.uses@1` + 物理盘点作业 | 精准回答「空间被谁吃掉了」，揪出 S3 隐形烧钱的残留分片与账外对象 |
| 3. 去重与业务归因 | 单节点逻辑容量 vs 物理去重容量与去重比；Top-N 资料空间、部门、MIME 类型（PDF/视频/图片/Office/归档）占比；对象冷热年龄分布（`<7d` / `7–90d` / `90–365d` / `>365d`） | `blob_placements` 聚合 + 空间/部门汇总 | 量化去重收益，为后续冷热分层和部门配额提供实证依据 |
| 4. 时序趋势与成本预测 | 7d / 30d / 90d 物理与逻辑增长曲线；按日均净增推算的磁盘/预算耗尽预计天数；实时 Ingress/Egress 带宽、GET/PUT/DELETE QPS 与 4xx/5xx 错误率；可选单价估算存储与出口月度费用 | `store_inventory_snapshots` 时序表 + `observedBlobStore` 环形窗口 | 提前 30 天预警扩容，量化云存储与 CDN/对象出口开销 |
| 5. 账实差异与一键处置 | 列出「库有物无（损坏/丢失）」与「物有库无（幽灵对象/超时分片）」清点结果，支持抽样 SHA-256 完整性校验与安全清理 | 物理盘点作业 + 抽检器 | 及时发现物理丢失或手动删桶导致的损坏引用 |

### 扩展至其余三类节点的统一遥测面

同一套节点遥测抽屉（点击 `/storage` 卡片或拓扑图节点滑出）顺势覆盖其余三类存储节点，形成统一观测语言：

- **Datastore 节点**：引擎物理占用（SQLite 主文件 + WAL 大小、PostgreSQL `pg_database_size` 与表/索引大小、MongoDB `dbStats` 存储与索引大小）、各集合行数与体积 Top-N、连接池活跃/等待数、EWMA RTT 与慢操作计数。
- **Cache 节点**：内存占用与 `maxmemory` 水位、Key 数量、命中率、驱逐率及限流器触发/降级计数（Memory 模式展示 L1 `hotcache` 聚合统计）。
- **PubSub 节点**：活跃频道数、本地订阅者数、每秒发布/消费消息速率与断线重连次数。

## 节点克隆、迁移与复制的第一性原理设计

把「克隆复制到同等类型节点」一刀切应用在全部存储类型上，会混淆四种本质不同的运维意图，且在缓存等无状态/瞬态引擎上属于过时反模式。应先将能力正交拆解为四类原语，再按四类 `StoreKind` 的数据语义分别设计。

### 四类正交操作原语

| 原语 | 核心语义 | 源与目标关系 | 典型场景 |
| --- | --- | --- | --- |
| **配置克隆（Clone Config）** | 复制节点连接模板、区域、TLS 与高级参数新建节点，不拷贝任何数据 | 互相独立 | 快速按生产模板建备节点、分片节点或测试节点（四类节点通用） |
| **快照克隆（Snapshot Clone）** | 抓取源节点某一逻辑一致时间点的数据写入独立目标节点 | 拷贝完成后独立演进 | 拉取生产副本到演练/审计环境（可选脱敏）、制作离线冷备份 |
| **在线迁移（Live Migration）** | 将在线业务的读/写从源节点零停机或极短中断切换至目标节点 | 切流后源节点退役 | SQLite 升级 PostgreSQL、本地磁盘迁 S3/R2、跨云换桶、高频域拆分或合并回 `native_acid` |
| **持续复制与分层（Replication & Tiering）** | 源与目标长期并存，按策略持续异步镜像或按冷热/密级路由 | 主备镜像或多池分层 | 本地主池 + 异地 S3 容灾、位腐自愈、历史版本自动沉降冷存、涉密空间驻留本地 |

### 对象存储节点（`KindBlob`）：从“整桶搬运”升维为 CAS 内容流转平面

Kanri 对象存储天然具备 **SHA-256 不可变内容寻址（CAS）** 特性：对象写入即不可变、天然无更新冲突。基于这一第一性原理，最小充分底座升维只需两步：

1. **引入对象位置账本（`blob_placements`）与 `blobHandle`**：记录每个 `sha256` 落位的 `storeId` 集合、状态（`replicating`/`ready`/`deleting`）、存储层级与最近校验时间（向下兼容存量单池记录，并将 `domains.profiles` 的 `avatars/` 纳入统一治理）。在 `objectstore.Store` 补齐原生 `CopyObject`（同引擎零流量服务端复制）与批量删除原语。
2. **在 `blobHandle` 上原生承载四种数据流转模式**：
   - **CAS 增量去重克隆（Delta Clone）**：源池 A → 目标池 B 仅对比缺失的 SHA-256 集合（并支持按 `blobs/`、`avatars/`、`preview/` 或特定资料空间筛选），流式边传边验 SHA-256，断点续传且支持并发/带宽限速，绝不重复传输目标池已有块。
   - **零停机在线对象池迁移（Read-Fallback + Backfill → Cutover）**：
     1. *Expand*：新上传直写目标池 B（或双写 A+B）；下载与预览先查 B，未命中自动回退读 A（可选触发异步 Read-Through 提升到 B）。
     2. *Backfill*：后台限速搬运 A 中存量块至 B 并逐块校验 SHA-256，更新位置账本。
     3. *Verify & Contract*：确认全部活跃引用 100% 落位 B 且零缺失后，关闭回退读并解除对 A 的依赖。全程零 404、零假去重、零停机。
   - **异地异步容灾镜像与位腐自愈（DR Mirror & Bit-Rot Scrubbing）**：主池写入经持久化 Outbox 异步镜像至 1..N 个灾备池并监控复制延迟（RPO）；主池熔断时自动切灾备池提供只读流；低速巡检周期性复算本地磁盘 SHA-256，发现静默损坏自动从健康副本拉回自愈。
   - **策略驱动冷热分层与数据驻留（Policy Tiering）**：支持按空间、密级标签或对象年龄自动分层——活跃热文件与缩略图留高速本地盘/S3 Standard，超过阈值天数的历史版本与归档空间沉降至低成本对象池，涉密空间锁定于内网加密池。

### 数据库节点（`KindDatastore`）：中立 AST 驱动的异构整池与域切片迁移

边写边遍历拷表会造成更新丢失、删除复活与 `TxPartners`（如 `accounts`↔`profiles`、`spaces`↔`acl`）跨集合撕裂；而依赖引擎私有 dump 工具则丢失了 Kanri 跨 SQLite ↔ PostgreSQL ↔ MongoDB 的异构优势。利用 Kanri 统一的 `contracts/infra/datastore` 抽象与 `dsHandle` 拦截层，可构建一套**引擎无关的异构克隆与迁移引擎**：

1. **三种业务范围**：
   - **整池克隆 / 引擎升配**：将源节点全部绑定域整迁至目标节点（例如 `sqlite-data` → `pg-prod`）。
   - **域切片拆分（Domain Extraction）**：只把单个高负载域（如 `domains.audit`）或一组关联域（自动识别 `TxPartners`，提示把 `domains.spaces` 与 `domains.acl` 打包同迁以维持 `native_acid`）迁往独立节点。
   - **域合并收敛（Consolidation）**：将多库重新合并到同一物理库，消除 `split_saga`。
2. **两种一致性执行模式**：
   - **模式 A — 写围栏静默快照克隆（Quiesced Clone，一期首选）**：通过 `dsHandle` 对目标 `ownerID` 集合施加**只读围栏**（读业务持续可用） → 排空在途事务 → 按 `_id` 游标分页抽数并经 `BatchInserter` 灌入目标库 → **先灌数据后建二级索引**以加速写入 → 按分块 Canonical JSON 摘要（Chunked Merkle Digest）100% 校验行数与内容一致 → 原子切换 `dsHandle` + 落盘与集群广播 → 解除写围栏。同构 SQLite 场景可优先走 `VACUUM INTO` 快车道；克隆到测试/演练库时支持**内置 PII/凭据脱敏管线**（自动清空会话、PAT、Webhook 密钥、密码哈希并掩码邮箱）。
   - **模式 B — 在线零停写迁移（Online Live Migration，大库演进）**：不采用易产生乱序覆盖的盲目双写，而采用**「变更键日志 + 限速回填 + 幂等追平 + 亚秒切流」**：
     1. *Shadow Change-Key Capture*：在 `dsHandle` 写路径记录变更的 `(collection, id, seq)` 脏键集合。
     2. *Throttled Backfill*：按主键区间分片限速回填存量，实时监测源库 EWMA RTT 自动退避保护线上延迟。
     3. *Idempotent Catch-up & Diff Repair*：按最新源文档幂等重放脏键（存在则 Replace，不存在则 Delete），天然免疫乱序竞争，并逐块校验哈希自动修复差异。
     4. *Sub-Second Cutover*：亚秒级写围栏追平最后数条脏键 → 核验零差异 → 原子切流，旧库保留只读冷静期供快速回退。

### 缓存节点（`KindCache`）：为什么“克隆缓存数据”是反模式

依据前述代码核查，Kanri 的 `KindCache` 不存任何持久化权威数据。对 Redis 执行 `SCAN` + `DUMP`/`RESTORE` 克隆全量 Key 不仅会造成主线程延迟尖刺与 TTL 漂移，还可能把已临近失效或已被吊销边界的瞬态数据误搬至新节点，属于过时设计。更合理的现代方案为：

1. **仅提供配置克隆（Duplicate Config）**，不提供瞬态缓存全量数据搬运。
2. **短窗口双读无损切流（Dual-Read Grace Cutover）**：在修复 `realtime/gateway` 缓存延迟求值与将 `locks` 协同票据迁入分布式缓存后，切换 `roles.cache` 时对 30–120 秒短期票据启用短暂双读（新票据写新节点，消费先查新节点未命中回查旧节点），等待 TTL 自然耗尽后自动关闭旧连接，实现零掉线热切。
3. **冷启动保护**：未来启用 L2 缓存后，通过 Singleflight 回源合并与渐进预热防雪崩，而非离线拷贝旧 Key。

### 消息总线节点（`KindPubSub`）：双发桥接实现零重启热切换

`KindPubSub`（Memory / Redis PubSub / NATS Core）为纯内存瞬态广播通道，无静态数据可克隆。当前 `ApplyBindings` 切换 PubSub 必须重启是为了防止“新旧节点订阅割裂导致会话吊销或 ACL 失效广播漏收”。升级方案为：

- **配置克隆** + **双发桥接切流（Dual-Publish Bridge）**：切流期间 `defaultBrokerFacade` 同时保持旧总线与新总线订阅，并向两条总线双发带 `eventId` 幂等去重标识的广播；待集群全节点完成新总线订阅确认后，摘除旧订阅并切回单发，从而消除 PubSub 切换必须重启的限制。

## 多节点生命周期编排与协同拓扑

多节点运行态需要把**「连通健康」**（`reachable` / `degraded` / `error`）与**「运行生命周期角色」**解耦，并严格依据四类存储引擎的数据语义剪裁合法状态，杜绝伪抽象与热路径性能退化。

### 按存储语义分型的节点生命周期状态机

| 存储类型 | 合法生命周期状态 | 状态说明与边界 |
| --- | --- | --- |
| **`KindBlob`（5 态）** | `idle` → `syncing` → `replica` ↔ `active` → `draining` → `idle` | 不可变 CAS 天然支持闲置待命、追平、热备/只读副本、主用与安全排空 |
| **`KindDatastore`（4 态）** | `idle` → `migrating` ↔ `active` → `draining` → `idle` | 不设应用层常驻副本态；高可用与读副本由数据库引擎原生集群承担，应用层仅承接有限期迁移与按域分治 |
| **`KindCache` / `KindPubSub`（3 态）** | `idle` ↔ `active` ↔ `draining` | 仅在 60 秒切流窗口进入 `draining`（双读宽限 / 双发桥接），稳态零代理开销 |

对象存储节点从闲置拉起、单活接班、主备协同到排空退场的完整状态流转如下：

```mermaid
stateDiagram-v2
    [*] --> Idle: 新建节点接入 (未绑定流量)
    Idle --> Syncing: 加入活跃池或发起追平作业
    Syncing --> Replica: 存量与增量校验一致 (热备或只读分流)
    Syncing --> Active: 单活接班直接切主
    Replica --> Active: 手动切主或主节点故障提升
    Active --> Draining: 发起排空退场 (停新写并结清在途)
    Replica --> Draining: 摘除副本角色
    Draining --> Idle: 依赖结清 (安全待命或可删除)
```

### 向下兼容的池组扩展（`blobGroups`）与三种现代协同模式

`topology.json` 保持 Schema v2 100% 向下兼容：现有单字符串绑定（例如 `roles.blob = "local-blobs"`）语义等价于单成员单活模式，老部署零迁徙、零额外开销。多节点编排以可选增量字段 `blobGroups` 按需启用（`roles.blob` 或域/空间绑定指向 `group:<groupId>`），支持三种模式：

1. **单活待命（`single_active`，默认）**：组内仅 1 个节点处于 `active`，其余节点保持 `idle` 待命；换池时将目标闲置节点拉入 `syncing` 追平校验后切主，原主节点 `draining` 退回 `idle`。
2. **一主多备异步镜像（`active_standby`）**：对象存储写入走单主快速路径，提交后经后台队列异步复制缺失 SHA-256 块至 1..N 个 `replica` 节点，提供 RPO 复制延迟监控、主池熔断自动故障转移读，以及可选的只读副本就近/低延迟分流。
3. **多活分域与策略分层（`active_active_routed_tiered`）**：
   - 数据库多活由既有按域绑定（`bindings[ownerID]`）承载，不同业务域绑定不同物理库各自保持单一写主权；
   - 对象存储支持热池、冷池与合规驻留池同时处于 `active` 状态，按资料空间、密级或对象年龄路由写入并允许各池独立挂载异步 `replica` 副本。

### 明确否决的过时与降性能设计

| 否决项 | 根因与风险 | 替代设计 |
| --- | --- | --- |
| 应用层数据库常驻主从镜像 / 异构双写多活 | 每次写入多 1 倍网络 RTT、读从库导致权限与写入可见性倒退、跨引擎冲突无法收口 | 引擎原生 HA（PG 流复制 / Patroni、Mongo 副本集）+ 应用层按域分治与有限期迁移 |
| 对象存储默认强同步多池双写上传 | 丧失客户端直传优势、P99 被最慢云桶拖死、可用性按节点相乘劣化 | 始终单主快速直传 + 后台异步 CAS 收敛（强同步仅作极少数低延迟内网合规可选项，绝不作默认） |
| 缓存与消息总线套用五态同步模型 | 缓存仅存几十秒瞬态票据与限流窗口，总线无静态数据，套同步态制造伪抽象与拷贝过期 Key 风险 | 统一收敛为 `idle ↔ active ↔ draining` 三态无损切流 |
| 流媒体读取逐次查库定位 `storeId` | 单文档多图与 `Range` 分片会引爆 N 次额外 DB 往返，直接退化当前 0 DB RTT 流路径 | 单活走原子指针直连；多池/分层在签发会话时将 `storeId` 内嵌进 HMAC 令牌，仅 404/故障回退备池 |
| 无位置账本约束的多写对象池并发 GC | 易误删尚未异步复制完的跨池对象块 | 写入按空间/层级单主权威，`blobs.gc-sweep` 绑定位置账本与在途复制租约安全锁 |

### 热路径性能不退化护栏

| 核心热路径 | 单活模式（默认） | 多节点镜像 / 分层模式 | 零退化保障机制 |
| --- | --- | --- | --- |
| 数据库读写（`dsHandle`） | 1 次原子指针读取（约 1 ns） | 与单活一致；仅在线迁移窗口期记录变更键 | 不做常驻应用层数据库双写或行级复制 |
| 文件上传（`PresignPut` / 分片） | 客户端直传主池，0 额外 RTT | 与单活一致，后台异步复制至备池 | 禁止默认强同步多池双写上传 |
| 文件预览 / 下载 / `Range` 流 | 0 次额外 DB 查询 | 0 次额外 DB 查询（仅 404/故障时回退备池） | 会话签发时将目标 `storeId` 内嵌进 HMAC 令牌 |
| 上传去重预检（`blobs/check`） | 1 次批量 DB 查询 | 1 次批量 DB 查询 | 位置信息随同一批 `IN` 查询返回，杜绝 N+1 |
| 缓存 / 消息总线 | 直连单实例 | 仅 60 秒切流窗口开启双读/双发，结束后归零 | 稳态零代理开销 |
| 节点遥测（`/storage`） | 内存原子计数 + `StatFS` + 缓存盘点快照 | 同左 | 严禁请求路径同步遍历磁盘或云桶 |

## 统一数据流转作业引擎与高阶扩展方向

将对象存储克隆/迁移/对账/分层、数据库整池/域切片迁移与一致性备份收敛进同一套**声明式数据流转引擎（Data Mobility Engine）**，通过持久化作业状态机与 Console `/storage` 新增的「数据流转」页签统一管控：

```mermaid
stateDiagram-v2
    [*] --> Planned: Dry-Run 影响与配额预演
    Planned --> Preparing: 探活 / 预建 Schema / 申请检查点租约
    Preparing --> Running: 限速回填 / 增量传输 (可暂停与断点续传)
    Running --> Paused: 手动暂停或源库 RTT 超阈值退避
    Paused --> Running: 恢复执行
    Running --> Verifying: 计数 + SHA-256 / Canonical Hash 校验
    Verifying --> CutoverReady: 校验通过 (快照模式直接完成)
    CutoverReady --> CuttingOver: 写围栏 / 原子切换句柄 / 集群广播
    CuttingOver --> Completed: 切流成功 (旧池进入只读冷静期)
    Verifying --> Failed: 差异超限或重试耗尽
    Running --> Canceled: 管理员中止 (自动清理目标半成品)
```

围绕该引擎可自然延伸出四项高价值架构演进：

1. **多节点拓扑真相源收敛**：将当前单机 `topology.json` 收敛为「极简 Bootstrap 引导（仅定位 `config` 库）+ `config` 库版本化权威拓扑 + `storage:topology-changed` 跨节点自动热重载」，彻底消除多副本部署下的拓扑分裂。
2. **`TxPartners` 智能打包护栏**：在 Console 选择迁移 `domains.spaces` 或 `domains.accounts` 等关联域时，向导自动识别全部 `TxPartners` 并默认推荐「打包同迁以维持 `native_acid`」，防止误拆出分布式 Saga。
3. **策略驱动的自动化存储治理**：在手动任务之上引入声明式策略（主备异步容灾 RPO 目标、按冷热年龄自动分层规则、定期 SHA-256 防位腐抽检、磁盘耗尽阈值告警），由调度器自动生成受管流转作业。
4. **统一备份与演练闭环**：复用数据库快照克隆与对象存储 CAS 增量清单，天然产出「数据库逻辑快照 + 对象池增量清点」的一体化一致性备份包，并支持一键克隆出脱敏演练环境用于升级前验证。

## 分期实施路线

| 阶段 | 聚焦范围 | 关键交付物 | 依赖与前置 |
| --- | --- | --- | --- |
| **Phase 1（底座加固）** | 消除结构缺口与实时观测盲区 | 修复 `ISS-030`（`blob_placements` 位置账本、`profiles` 补齐 `KindBlob` 声明、`gateway` 延迟缓存解析）；解耦拓扑快照中的「连通健康」与「生命周期状态」；在流媒体 HMAC 令牌预留可选 `storeId` 提示；扩展 `objectstore` `CopyObject`/批量删除、`observedBlobStore`、`StatFS` 与单节点遥测 API | 衔接 [iteration-roadmap.md](iteration-roadmap.md) Wave 0 |
| **Phase 2（全节点可视化与单活接班）** | 节点使用量可视化、配置克隆与单活平滑接班 | 物理盘点与账实对账作业；Console `/storage` 节点卡片水位条、生命周期徽标与 **Node Telemetry & Operations Drawer**；四类节点「配置克隆」；对象存储 CAS 增量去重克隆与 `Idle → Syncing → Active → Draining → Idle` 单活接班闭环；数据库模式 A（写围栏静默快照克隆 + 校验 + 脱敏选项） | 依赖 Phase 1 |
| **Phase 3（零停机迁移、主备镜像与集群同步）** | 生产级平滑切流与对象存储异步容灾 | 引入可选 `blobGroups` 增量拓扑（向下兼容单活快路径），上线对象存储 Read-Fallback + Backfill 零停机迁移与一主多备异步镜像（RPO 监控 + 故障转移读 + 位置感知 GC 锁）；数据库模式 B（变更键日志 + 限速回填 + 亚秒切流）；Cache/PubSub 三态无损切流；多节点拓扑版本化同步与 Console「数据流转」管控台 | 依赖 Phase 2 |
| **Phase 4（多活分层、容灾自愈与备份演练）** | 声明式策略与企业级容灾 | `blobGroups` 开放多活分层与空间/密级驻留路由（各活跃池可独立挂载异步副本）；定期 SHA-256 位腐自愈、云存储费用估算、容量耗尽预测与一键一致性备份/脱敏演练克隆 | 依赖 Phase 3 |
