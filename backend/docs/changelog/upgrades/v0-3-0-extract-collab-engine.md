# v0.3.0 拆分多模态实时协同引擎 `domains/collab/engine`

## 变更

- 将原附着于 `domains/library/locks` 的协同原型拆分为独立扩展叶 `domains/collab/engine`，支持云文档（`Y.XmlFragment("blocks")` + `Y.Map("pageMeta")`）、无限白板（`canvas`）、在线电子表格（`sheets`）与代码（`codemirror`）多模态权威 CRDT 房间。
- 路由 `POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/session`、`POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/archive`、`GET /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/ws` 归属转移至 `domains.collab.http`，并新增 `GET /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/presence`。
- 服务端直接应答 `SyncStep1 -> SyncStep2` 并持久化 `collab_docs`、`collab_updates`、`collab_blob_refs`，下线旧集合 `kb_collab_docs`、`kb_collab_updates` 与 `domains.locks.worker`。
- 新增 `domains.collab.blob-uses` 与 `asyncworker` 跨叶登记，纳入两阶段 Blob GC；新增 `doc:<spaceId>:<nodeId>` 实时频道授权器与跨节点在线状态 Gossip。

## 迁移

- 升级前无需手工执行数据迁移脚本；服务端在首次打开协同房间时以节点最新权威 CAS 版本（`kb_node_versions`）自动初始化 `collab_docs`，并在空闲 15 秒或显式归档时写回权威版本。
- 原有 `library.collab` 运行时配置保持兼容，`collab.engine` 命名空间提供独立的房间容量、检查点间隔与帧上限配置。

## 回切与双向兼容

- 所有协同变更在落盘检查点时均写入标准 `kb_nodes` / `kb_node_versions` 与 CAS Blobs，不改动既有空间或权限集合结构。
- 若需回切至旧版本，已检查点归档的文档版本完全可读；未归档的临时增量留存在 `collab_updates` 集合中不会影响旧版本启动。
