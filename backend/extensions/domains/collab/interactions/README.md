# Interactions (`domains.interactions`)

云文档轻互动扩展叶，负责文档表情表态（`doc_reactions`）、Track Changes 修订建议（`doc_suggestions`）与文档内嵌投票（`doc_poll_votes`）。完整机器契约见 [openapi.yaml](openapi.yaml)。

## 接口与鉴权

全部路由挂载于 `/api/v1/spaces/{spaceId}/nodes/{nodeId}/{reactions,suggestions,polls}*` 并通过 `sessionguard.decisions@1` 与 `acl.evaluator@1` 校验：

- 查看列表、表情表态、投票、提交修订建议：需目标文档 `preview`（或 `browse`）能力。
- 采纳或拒绝修订建议（`/suggestions/{suggestionId}/accept|reject`）：严格要求目标文档 `edit` 能力。

## 能力详解与调用示例

```bash
# 切换文档表情表态
curl -X POST http://localhost:8080/api/v1/spaces/spc_1/nodes/nod_1/reactions/toggle \
  -H "Content-Type: application/json" \
  -d '{"emoji":"👍"}'

# 提交文本修订建议
curl -X POST http://localhost:8080/api/v1/spaces/spc_1/nodes/nod_1/suggestions \
  -H "Content-Type: application/json" \
  -d '{"quote":"old text","proposedText":"new text"}'
```

## 错误示范与排障

- **404 `interactions.not_found`**：目标文档不存在或调用方无权预览（防探测隐匿返回 404）。
- **403 `interactions.forbidden`**：仅具备预览权限的成员尝试采纳或拒绝修订建议。
- **422 `interactions.invalid_input`**：空表情、超长提案文本或非法选项键。
