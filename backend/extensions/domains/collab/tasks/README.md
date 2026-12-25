# Tasks (`domains.tasks`)

协作任务中心（`collab_tasks`）扩展叶，负责个人/团队任务全生命周期管理以及云文档 Markdown 待办复选框（`- [ ]` / `- [x]`）双向同步。完整机器契约见 [openapi.yaml](openapi.yaml)。

## 接口与鉴权

- `GET /api/v1/me/tasks`、`POST /api/v1/tasks`、`PATCH /api/v1/tasks/{taskId}`、`DELETE /api/v1/tasks/{taskId}`：严格执行任务隐私隔离，仅创建者、负责人（`assigneeIds`）或超级管理员可见与修改。
- `POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/doc-tasks/sync`：按 `sourceBlockRef` 幂等同步云文档中的复选框待办项，执行前验证目标节点存在性与 ACL 访问权限。

## 能力详解与调用示例

```bash
# 新建协作任务
curl -X POST http://localhost:8080/api/v1/tasks \
  -H "Content-Type: application/json" \
  -d '{"title":"Review Q4 PRD","priority":"p1","dueAt":"2026-12-31"}'

# 同步云文档复选框清单
curl -X POST http://localhost:8080/api/v1/spaces/spc_1/nodes/nod_1/doc-tasks/sync \
  -H "Content-Type: application/json" \
  -d '{"items":[{"blockRef":"line:12","title":"Publish release notes","checked":false}]}'
```

## 错误示范与排障

- **403 `tasks.forbidden`**：非创建者且非负责人尝试更新或删除他人任务。
- **404 `tasks.not_found`**：任务不存在或云文档同步目标节点不存在。
- **422 `tasks.invalid_input`**：任务标题为空、超出 240 字符或传入非法状态值（仅支持 `open` / `done`）。
