# `domains/collab/engine` — 多模态实时协同引擎

本扩展叶承接 Kanri 云文档（`Y.XmlFragment("blocks")` + `Y.Map("pageMeta")`）、无限白板（`canvas`）、在线电子表格（`sheets`）与纯文本代码（`codemirror`）的权威 Yjs CRDT 协同房间、增量 WAL 持久化、空闲自动检查点落盘与跨节点实时权限收敛。

## 接口与鉴权

完整机器契约见 [openapi.yaml](openapi.yaml)。全部路由均需有效登录态（Cookie 会话或 PAT），并经三平面权限（`Teams SCP × RBAC × 12 项 ACL`）与节点锁/保留策略准入校验：

| 方法与路径 | 鉴权与能力要求 | 说明 |
|---|---|---|
| `POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/session` | `preview`（只读观察）或 `edit`（可写协同） | 签发一次性协同 WebSocket 票据与只读标记 |
| `GET /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/ws?ticket=...` | 单次消费票据 + CSWSH Origin 校验 | 升级为 Yjs Sync/Awareness 二进制双工流 |
| `GET /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/presence` | `browse` 或 `preview` | 返回房间活跃状态与实时在线协作者 |
| `POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/collab/archive` | `edit` | 强制刷盘当前权威 `Y.Doc` 为新的 CAS 历史版本 |

## 能力详解与调用示例

1. **申请协同会话票据**：

```bash
curl -X POST "https://kb.example.com/api/v1/spaces/<spaceId>/nodes/<nodeId>/collab/session" \
  -H "Cookie: kanri_session=<token>" \
  -H "Content-Type: application/json" \
  -d '{"mode":"page"}'
```

2. **建立多模态 CRDT 连接**：使用返回体中的 `wsPath`（附带单次 `ticket`）建立 WebSocket，发送 Yjs `SyncStep1` 帧后由服务端权威直接回复 `SyncStep2`；前端无须也不得发送未校验的明文快照帧。
3. **自动检查点与显式归档**：房间空闲 15 秒或显式调用 `/collab/archive` 时，服务端将 `Y.Doc` 权威物化为 Markdown/JSON 并经 `spaces.version-writer@1` 提交 CAS 版本，同步推进 `headRevision`、全文检索、AI 索引与桌面同步；同时将引用的 CAS Blob 哈希登记至 `collab_blob_refs`，受 `blobs.uses@1` 保护免被孤儿 GC 误删。

## 错误示范与排障

- **错误示范：复用一次性 `ticket` 重连 WebSocket**：票据一经核销立即失效，断线重连必须重新调用 `POST .../collab/session` 获取新票据，否则握手返回 `401 collab.invalid_ticket`。
- **错误示范：被他人排他锁定的文档强行协同写入**：当目标节点存在他人持有的排他签出锁时，会话申请返回 `423 collab.node_locked`，需等待锁释放或由管理员在控制台解锁。
- **权限动态降级与踢出**：当空间 `SpaceACLEpoch`、团队成员关系或角色权限在协同中途变更时，已降为只读的连接会收到 `{"type":"acl_updated","readOnly":true}` 控制帧；已丧失访问权的连接会被服务端以 WebSocket 状态码 `4403` 立即关闭并停止重连。
