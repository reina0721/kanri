# 卷 03：多人在线编辑与全站实时在场底座重塑（CRDT × Presence × 离线优先）

[← 上一卷：现代工作区信息架构与站点发布](02-workspace-ia-personal-space-and-wiki-tree.md) · [返回总纲](README.md) · [下一卷：关系型多维数据库与自动化引擎 →](04-bitable-multidimensional-tables-and-online-sheets.md)

多人在线编辑与全站实时感知，是飞书与 Notion 区别于一切传统文档管理系统的**心脏**。针对卷 01 查实的旧版在线功能六大根因缺陷（寄居在 `locks` 模块、硬编码 `Y.Text("codemirror")` 导致可视化态无协同、盲信客户端明文 `snapshot`、权限吊销不断连、不点归档即与主库/检索/桌面同步分裂、全站 `isOnline: false`），本卷对整套在线协同与实时在场底座进行彻底的现代化重塑。

## 一、解耦与立新：剥离 `library/locks`，建立独立 `domains/collab/engine`

### 1. 职责各归其位的清晰划界
- **`domains/library/locks` 回归纯粹的二进制文件签出锁**：仅服务于无法进行结构化 CRDT 合并的传统不透明二进制大文件（如 `.psd`、`.cad`、未转换的旧 `.doc` 或桌面端独占编辑锁定），清退其内部塞入的 `yjs.go` 与 `collab.go` 过渡代码；
- **新建自治核心叶 `backend/extensions/domains/collab/engine`**：专职承载全站所有活体协作对象（云页面、关系型数据库视图与元数据、无限白板画板、原生在线电子表格）的**多模态 Yjs CRDT 权威房间、增量 WAL 持久化、权限动态守卫与自动 CAS 版本物化（Materializer）**；
- **升级 `domains/realtime/gateway` 与 `presence`**：提供跨标签页单连接复用的全站事件流、员工真实在线状态、页面级实时观众头像栈与视角跟随信令。

## 二、多模态 `Y.Doc` 文档结构与本地优先（Local-First）离线同步

### 1. 告别扁平 `Y.Text("codemirror")`，确立结构化多模态 `Y.Doc` 契约

每一篇云页面或协作画布对应一个以 `nodeId` 标识的根 `Y.Doc`，内部按强语义命名容器组织，天然支撑富块编辑、属性联动与批注锚定同频同步：

| `Y.Doc` 顶层共享类型 | 承载内容 | 解决的旧设计痛点 |
| --- | --- | --- |
| `Y.XmlFragment("blocks")` | TipTap v3 / ProseMirror 完整结构化富内容块树（标题、段落、分栏、折叠、内嵌数据库视图块、表格、任务块等） | **直接打通默认可视化模式的多人逐字/逐块无冲突实时光标协同**，每人拥有基于 `Y.UndoManager` 的独立撤销栈（不会撤销掉同事刚敲的字！） |
| `Y.Map("pageMeta")` | 页面标题、Emoji/自定义图标、封面图焦点、版面宽度偏好与置顶属性 | 某人改标题或换图标时，同屏所有人与左侧目录树毫秒级平滑同步 |
| `Y.Map("annotations")` | 划词批注与修订建议（Track Changes）的 `Y.RelativePosition` 锚点及状态元数据 | 无论前文增删多少段落，划词黄线与修订建议精确锚定在原语义位置永不漂移 |
| `Y.Map("canvas")` / `Y.Map("sheets")` | 当节点为无限白板画板或原生在线电子表格时，承载矢量图元映射表或工作表单元格增量树 | 同一套底层协同传输、鉴权、离线缓存与快照休眠机制通吃文档、白板与电子表格 |

### 2. 浏览器本地优先（`y-indexeddb`）秒开与弱网离线无损续写
- **首帧 `<15ms` 瞬时水合 + 后台增量追平**：
  - 在满足 DLP 离线缓存策略（非 `preview_only` 且非高密禁缓存节点）的前提下，前端协同层按 `accountId + nodeId` 挂载加密/隔离的 IndexedDB 增量存储（登出或会话失效时一键物理清空）；
  - 再次打开常看文档时立即呈现本地最新状态，同时通过 WebSocket 发送 `SyncStep1 (StateVector)` 仅拉取离线期间的差异字节（几百字节级）；即使高铁进隧道断网 20 分钟继续码字，恢复联网瞬间基于 CRDT 数学交换律自动无损合流，**彻底终结文本编辑的 `409 Conflict` 人工合并弹窗**！
- **多标签页单连接复用（`BroadcastChannel` + `Web Locks`）**：
  - 同一浏览器打开 10 个工作区标签页时，自动选举单一 Leader 标签页维持全局实时 WebSocket，并在同文档多标签页间通过 `BroadcastChannel` 零延迟同步 `Y.Doc` 更新与在线状态，把 1C1G 服务器的并发连接与心跳开销压降 80%。

## 三、服务端权威房间、权限毫秒级吊销与自动 CAS 版本桥接（消灭双脑分裂）

这是把表层顺滑协同与里层企业安全、多存储、桌面同步严丝合缝咬死的核心机制：

```mermaid
sequenceDiagram
    participant ClientA as 协作者 A (TipTap + IndexedDB)
    participant ClientB as 协作者 B (只读或协同)
    participant Room as collab/engine 权威内存房间 (ygo CRDT)
    participant ACL as access/acl (SpaceACLEpoch 订阅)
    participant Store as datastore (collab_updates + spaces CAS 版本)
    participant Consumers as 全文/AI 索引 & kanri-desktop 同步端

    ClientA->>Room: 二进制 Yjs SyncUpdate 帧
    Note over Room: 1. 拒绝信任任何客户端明文 snapshot 覆盖；<br/>2. 实时核验该连接当前写权限位（非 ReadOnly）且单帧结构合法
    Room->>Store: 追加批量合并的增量 WAL (collab_update_log, ds: 跨存储兼容)
    Room-->>ClientB: 毫秒级广播二进制增量与 Awareness 光标帧

    ACL-->>Room: 广播 space.acl_changed / 用户权限降级或移出部门
    Note over Room: 立即重算房间内所有活跃连接的有效权限：<br/>编辑降为只读则即时切换连接写栅栏并下发 {"type":"acl_downgraded","readOnly":true}；<br/>彻底失去 preview 权限则立即发送 4403 关闭帧断开连接！

    Note over Room,Store: 触发条件：① 连续编辑满阈值 ② 停笔静默 15s ③ 最后一人离开房间 ④ 用户点“创建命名里程碑”
    Room->>Store: 服务端权威序列化当前 Y.Doc -> 写入不可变 CAS Blob & spaces NodeVersion (推进 headRevision) -> 压缩归档 WAL 并休眠空闲房间释放内存
    Store-->>Consumers: 投递 domainevents: 自动刷新全文检索/AI 向量索引 & 通知桌面端增量拉取最新文件！
```

### 关键工程细节拆解（六维防漏）
1. **双入口彻底统一，消灭双脑（Zero Split-Brain）**：
   - 当某文档存在活跃协同房间（或未刷盘的 `collab_update_log`）时，任何外部写入请求（如 REST API 修改、`kanri-cli publish` 或 `kanri-desktop` 桌面同步推送新版本）统一经过 `collab/engine` 的协调门控：若房间空闲则直接基于新版本重播种 CRDT 基线；若有人正在线编辑，则以原子 CRDT 差异事务合入房间（或按策略生成带冲突分支提示的历史快照），绝不发生后台静默覆盖在线房间内存数据的事故。
2. **1C1G 内存有界保护（Idle Room Eviction & Compaction）**：
   - 房间最后一个连接断开（或静默超时）后，服务端完成一次 `compactYjsUpdates` + CAS 版本物化，随即彻底卸载内存中的 `crdt.Doc` 实例；支持配置全局最大活跃内存房间数与单帧体积上限。
3. **跨节点水平扩展就绪**：
   - 房间消息总线对接微内核 `pubsub` 抽象（单机默认零开销内存总线，多节点部署切换 Redis / NATS 时通过粘性会话或房间频道转发平滑扩展）。
4. **源码态与块级历史溯源（Block Blame & Time-Travel Slider）**：
   - 切换至 `Markdown` 源码视图时，由本地同一份 `Y.Doc` 双向受控投影，不再分裂为两套独立文档；
   - 历史版本抽屉升级为**可视化时间轴滑杆（Time-Travel Slider）+ 块级增删高亮 Diff**：支持悬停正文任意段落查看“最后由谁在何时修改”，并可单键将历史上某一个被误删的段落（或整篇版本）无损恢复到当前活跃协同房间中！

## 四、全站鲜活在线在场引擎（Workspace Presence & Spotlight 视角跟随）

彻底修掉线上 `/api/v1/me` 常年 `isOnline: false` 的死气沉沉状态：

1. **三层真实在场感知**：
   - **组织级在线状态**：基于全局 `RealtimeClient` WebSocket 连接与前端活跃度探测，实时维护 `在线（绿点）`、`近期活跃/暂离（琥珀点）`、`离线（灰点 + 最后在线相对时间）`，支持个人隐私开关「隐身/免打扰」；
   - **空间与目录级在场**：目录页与数据库顶栏温和展示当前同在此处浏览的同事头像；
   - **页面/画板/表格同屏协作与「跟随主讲人视角（Follow / Spotlight）」**：
     - 顶栏右侧实时排列当前在场协作者彩色头像栈；
     - **点击任意协作者头像 → 一键进入“跟随 TA 的视角”**（视口顶部浮现清爽胶囊“正在跟随 小林 的视角 · 滚动鼠标或按 Esc 随时退出自由浏览”），团队开周会过项目看板、审策划剧本或讲架构画板时，所有人屏幕平滑跟随主讲人滚动与光标跳动，甚至无需开笨重的屏幕共享视频流！
