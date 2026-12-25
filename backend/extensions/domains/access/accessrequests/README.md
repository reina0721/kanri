# Access Requests (`domains.accessrequests`)

自助权限申请与审批闭环扩展叶：为空间与文档无权限/低权限用户提供探测、申请、审批、拒签、催办与实时自动解锁能力。完整机器契约见 [openapi.yaml](openapi.yaml)。

## 接口与鉴权

所有路径均挂载于 `/api/v1/access-requests*` 并经 `sessionguard.decisions@1` 校验会话态：

- `GET /api/v1/access-requests/probe`：任意登录用户探测目标空间/节点的当前权限与待办申请。
- `POST /api/v1/access-requests`：提交权限提升或访问申请（`viewer` / `commenter` / `download` / `editor` / `manager`）。
- `GET /api/v1/access-requests/inbox`：按 `scope=review|mine` 查询待审批或本人申请队列。
- `POST /api/v1/access-requests/{requestId}/approve` 与 `/reject`：仅目标空间管理员或具备 `admin.spaces.override-acl` 的超级管理员可执行。
- `POST /api/v1/access-requests/{requestId}/remind`：仅申请人本人触发，受 1 小时防骚扰冷却保护。

## 能力详解与调用示例

```bash
curl -X POST http://localhost:8080/api/v1/access-requests \
  -H "Content-Type: application/json" \
  -d '{"spaceId":"spc_demo","nodeId":"nod_doc1","requestedTier":"editor","reason":"Need to co-edit PRD"}'
```

审批通过时通过 `acl.rule-granter@1` 原子写入 ACL 规则，并向申请人推送 `access_request.approved` 实时事件实现无刷新自动解锁。

## 错误示范与排障

- **403 `accessrequests.forbidden`**：非审批人调用 `/approve` 或 `/reject`。请确认调用方在目标空间具备 `manage_acl` 能力。
- **429 `accessrequests.remind_cooldown`**：距上次催办不足 1 小时。等待冷却窗口结束再重试。
- **422 `accessrequests.invalid_input`**：传入未知 `requestedTier` 或空 `spaceId`。
