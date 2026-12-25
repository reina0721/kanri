# `domains/collab/engine` — 多模态实时协同引擎

本扩展叶承接 Kanri 云文档（`page`：`Y.XmlFragment("blocks")` + `Y.Map("pageMeta")`）、无限白板（`canvas`：`Y.Map("canvas")`）、在线电子表格（`sheet`：`Y.Map("sheets")`）与纯文本代码（`code`：`Y.Text("codemirror")`）的权威 Yjs CRDT 协同房间、增量 WAL 持久化、空闲自动检查点落盘与跨节点实时权限收敛。

## 接口与鉴权

完整机器契约见 [openapi.yaml](openapi.yaml)。全部路由均需有效登录态（Cookie 会话或 PAT），并经三平面权限（`Teams SCP × RBAC × 12 项 ACL`）、排他签出锁（`locks.checker@1`）与保留策略准入校验：

| 方法与路径 | 鉴权与能力要求 | 说明 |
|---|---|---|
| `POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/session` | `preview`（只读观察）或 `edit`（可写协同） | 签发一次性协同 WebSocket 票据、模态契约（`modality` / `docField`）与只读标记 |
| `GET /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/ws?ticket=...` | 单次消费票据 + CSWSH Origin 校验 | 升级为 Yjs Sync/Awareness 二进制双工流 |
| `GET /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/presence` | `preview` 或 `edit` | 返回房间实时在线协作者列表 |
| `POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/archive` | `edit` | 强制刷盘当前权威 `Y.Doc` 为新的 CAS 历史版本 |

## 能力详解与调用示例

1. **申请协同会话票据**：通过 `modality` 显式指定协同模态（`page`、`canvas`、`sheet`、`code`），省略时按节点扩展名、预览类型与 MIME 自动推断：

```bash
curl -X POST "https://kb.example.com/api/v1/spaces/<spaceId>/nodes/<nodeId>/collab/session" \
  -H "Cookie: kanri_session=<token>" \
  -H "Content-Type: application/json" \
  -d '{"modality":"page"}'
```

2. **建立多模态 CRDT 连接**：客户端依据返回体中的 `modality`、`docField` 与 `wsPath`（附带单次 `ticket`）建立 WebSocket，按模态绑定对应 Yjs 根字段（云文档绑定 `Y.XmlFragment("blocks")` 与 `Y.Map("pageMeta")`，代码与纯文本显式使用 `code` 模态下的 `Y.Text("codemirror")`）。握手阶段由服务端推送权威状态并响应客户端 `SyncStep1 -> SyncStep2` 同步；服务端忽略文本帧中的客户端明文快照，仅接收只读安全的 `spotlight` 视口信号。
3. **自动检查点与显式归档**：房间空闲 15 秒或显式调用 `/collab/archive` 时，服务端将权威 `Y.Doc` 物化为 Markdown/JSON/纯文本并经 `spaces.version-writer@1` 提交 CAS 版本，同步推进 `headRevision`、全文检索、AI 索引与桌面同步；同时将引用的 CAS Blob 哈希登记至 `collab_blob_refs`，受 `blobs.uses@1` 保护免被孤儿 GC 误删。

## 错误示范与排障

- **错误示范：复用一次性 `ticket` 重连 WebSocket**：票据一经核销立即失效，断线重连需重新调用 `POST .../collab/session` 获取新票据，否则握手返回 `401 collab.invalid_ticket`。
- **排他签出锁与协同写入冲突**：当目标节点存在他人持有的排他签出锁时，`POST .../collab/session` 自动降级为只读观察会话（`201` 且 `readOnly: true`），房间内订阅 `locks:space-invalidated` 事件的既有连接会即时收到 `{"type":"acl_updated","readOnly":true}` 并拒绝后续 CRDT 写入；调用 `POST .../collab/archive` 返回 `409 collab.lock_conflict`，需等待锁释放或由管理员解锁后重试。
- **权限动态降级与踢出**：当空间 `SpaceACLEpoch`、团队成员关系或角色权限在协同中途变更时，已降为只读的连接会收到 `{"type":"acl_updated","readOnly":true}` 控制帧；已丧失访问权的连接会被服务端发送 `acl_revoked` 并以 WebSocket 状态码 `4403` 关闭，客户端收到后停止重连。
