# domains/library/forms

独立自治的云原生高颜值问卷调研与业务收集表单扩展叶（`.kform`），聚焦 `survey`（问卷调研）与 `intake`（业务提报收集）双模式，基于 6 张引擎无关 `ds:` 集合（`forms_definitions`、`forms_questions`、`forms_logic_rules`、`forms_share_policies`、`forms_submissions`、`forms_guest_upload_grants`）持久化存储，完整契约见 [openapi.yaml](openapi.yaml)。

## 接口与鉴权

- **空间表单设计器与统计明细**（`/api/v1/spaces/{spaceId}/nodes/{nodeId}/form*`）：要求有效登录会话并校验空间节点 `preview`（只读/导出）或 `edit`（保存题目/逻辑/策略/删答卷）细粒度 ACL 能力。
- **公开与内部填报端**（`/api/v1/forms/public/{shareToken}*`）：按 `accessScope`（`org_authenticated` / `org_scoped_teams_roles` / `public_anonymous`）、访问密码与时间窗口动态鉴权；匿名模式下服务端严格清空 `submitterAccountId` 防止身份反查。
- **跨空间治理审计**（`/api/v1/admin/forms*`）：要求管理台 `admin.shares.read` / `admin.shares.write` 权限，支持跨空间检索及紧急暂停/关闭异常表单。

## 能力详解与调用示例

- 支持 18 类题型、多页分节、复合条件显隐跳题、总份数与单人限填、防公式注入的 CSV 导出（`GET .../submissions/export`），以及绑定单道附件题的受控访客 CAS 上传令牌（`POST /api/v1/forms/public/{shareToken}/upload-grant`）。
- 挂载 `spaces.node-lifecycle-hooks@1` 与 `blobs.uses@1`：节点复制时自动深拷贝题目与逻辑并生成全新空白答卷池及草稿令牌；移入回收站自动暂停收集；彻底清除级联删除全部子集合；空间打包导出可读 `.md` + `_responses.csv`。

```http
GET /api/v1/forms/public/{shareToken} HTTP/1.1
X-Form-Password: optional-passcode
```

## 错误示范与排障

- **未发布表单直接提交**：当策略处于 `draft` / `paused` / `closed` 或超出 `opensAt` / `closesAt` 窗口时，服务端返回 `410 forms.closed`；需先调用 `PATCH .../form/policy` 将状态设为 `collecting`。
- **对非附件题申请访客上传令牌**：传入非 `attachment` 题型 `questionId` 或关闭 `library.forms.guestAttachmentsEnabled` 时，服务端拒绝并返回 `403 forms.upload_grant_denied`。
- **超过限填次数**：触发 `maxSubmissionsTotal` 或 `maxSubmissionsPerUser` 时返回 `429 forms.submission_limit_reached`。
