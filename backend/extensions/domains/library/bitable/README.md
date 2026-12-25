# Bitable (`domains.bitable`)

Kanri Base 多维表格（`.kbase`）扩展叶，提供多数据表、14 类强类型字段、Grid/Kanban/Form/Dashboard 多视图、单元格级乐观并发更新、记录评论与独立 Form RLS 收集表单。完整机器契约见 [openapi.yaml](openapi.yaml)。

## 接口与鉴权

- 空间内接口（`/api/v1/spaces/{spaceId}/nodes/{nodeId}/bitable*`）：需登录会话并实时校验目标节点 ACL；读取快照与记录需 `preview` 或 `browse`，变更表结构与记录需 `edit`。
- 公开/内部收集表单接口（`GET /api/v1/bitable/forms/{formToken}` 与 `POST /api/v1/bitable/forms/{formToken}/submit`）：当 `formPublic=false` 时强制登录；任何情况下仅返回表单字段定义与新增回执，绝不泄露表内已有记录。
- 附件单元格中的 CAS `blobHash` 由 `domains.bitable.blob-uses`（`blobs.uses` 槽位）扫描保护，避免被孤儿 GC 回收。

## 能力详解与调用示例

```bash
# 读取多维表完整结构（首次打开自动初始化默认表与 Grid/Kanban/Dashboard 视图）
curl http://localhost:8080/api/v1/spaces/spc_1/nodes/nod_base/bitable

# 乐观并发更新单元格
curl -X PATCH http://localhost:8080/api/v1/spaces/spc_1/nodes/nod_base/bitable/tables/tbl_1/records/rec_1 \
  -H "Content-Type: application/json" \
  -d '{"cells":{"fld_status":"done"},"expectedVersion":1}'
```

## 错误示范与排障

- **409 `bitable.conflict`**：携带过期的 `expectedVersion` 提交单元格更新。重新拉取记录最新 `version` 后合并重试。
- **403 `bitable.forbidden`**：匿名访问未开启 `formPublic` 的表单，或只读用户调用写入接口。
- **422 `bitable.invalid_input`**：尝试删除主字段（`primary: true`）或传入不支持的字段/视图类型。
