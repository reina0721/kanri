# domains/ai/mcp

Model Context Protocol (MCP) Streamable HTTP 服务端扩展叶，基于 `github.com/mark3labs/mcp-go`（MIT）向 Claude Desktop、Cursor、OpenAI Codex 等外部智能体暴露受三平面 ACL 与 PAT 作用域约束的工作区读写工具，并落盘调用审计日志。

## 职责与边界

- 持久化集合：`mcp_call_logs`（按 `accountId` + `createdAt` 建立索引，归属默认 `RoleData`）。
- 零跨叶直接导入：仅通过 `acl.evaluator@1`、`spaces.metadata-reader@1`、`spaces.version-writer@1`、`blobs.store@1` 结构化端口协同工作。
- 安全边界：使用 PAT 调用 `POST /api/v1/mcp` 时必须具备 `mcp:tools` 作用域，且目标空间必须命中 `AllowedSpaces` 白名单与实时三平面 ACL。

## 接口与鉴权

完整 OpenAPI 契约见 [openapi.yaml](openapi.yaml)。

| 端点 | 鉴权要求 | 说明 |
|---|---|---|
| `POST /api/v1/mcp` | 登录态或含 `mcp:tools` 作用域的 PAT | MCP Streamable HTTP JSON-RPC 2.0 入口，提供 `list_spaces`、`search_docs`、`read_doc`、`create_doc` 工具 |
| `GET /api/v1/mcp/logs` | 登录态 | 查询当前账号最近的 MCP 工具调用审计日志 |

## 能力详解与调用示例

外部客户端配置示例：

```json
{
  "mcpServers": {
    "kanri": {
      "url": "https://your-kanri.example.com/api/v1/mcp",
      "headers": {
        "Authorization": "Bearer kanri_pat_xxx"
      }
    }
  }
}
```

初始化并列出工具：

```bash
curl -X POST http://127.0.0.1:30010/api/v1/mcp \
  -H "Authorization: Bearer $KANRI_PAT" \
  -H "Content-Type: application/json" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}'
```

## 错误示范与排障

- `403 mcp.forbidden`：PAT 未勾选 `mcp:tools` 作用域，或请求的空间不在 PAT 的 `allowedSpaceIds` 列表内。
- 工具返回 `access denied`：当前账号对目标空间或节点缺少对应的 `browse` / `preview` / `create` 权限。
- 审计追踪：通过 `GET /api/v1/mcp/logs` 查看每次工具调用的耗时、目标节点与放行/拒绝状态。
