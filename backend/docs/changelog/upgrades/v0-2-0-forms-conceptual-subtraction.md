# v0.2.0 表单扩展叶概念减法与多维表/离线对账契约演进

## 变更

- `domains/library/forms` 聚焦问卷调研（`survey`）与业务收集（`intake`）双模式，移除 `quiz_exam`、`weighted_assessment` 模式、`ScoringConfig`、`QuizResult` 持久化字段及 `PATCH /api/v1/spaces/{spaceId}/nodes/{nodeId}/form/submissions/{submissionId}/score` 阅卷路由，新增防公式注入 CSV 导出路由 `GET /api/v1/spaces/{spaceId}/nodes/{nodeId}/form/submissions/export`。
- `domains/library/bitable` 新增引擎无关视图查询路由 `POST .../records/query`、批量补丁路由 `POST .../records/batch-patch` 与记录富文档正文路由 `GET/PUT .../records/{recordId}/doc`（集合 `bitable_record_docs`）。
- `domains/library/spaces` 新增 Local-First 离线 UUIDv7 建树对账路由 `POST /api/v1/spaces/{spaceId}/offline-mutations/reconcile`。

## 迁移

- 既有 `forms_definitions` 与 `forms_submissions` 文档中未引用的历史评分字段在读取时自动忽略，无需执行停机表结构变更；新保存的表单仅接受 `survey` 或 `intake` 模式。
- `bitable_record_docs` 集合与索引随服务启动幂等自动创建。

## 回切与双向兼容

- `bitable` 与 `spaces` 新增路由及可选字段完全向后兼容；回切至旧版本二进制时，新增集合与字段保持惰性忽略，不影响已有数据读写。
- 已依赖 `forms` 考试阅卷路由的外部脚本需在升级前停用对应调用；主线版本不再提供在线考试自动判分与主观阅卷接口。
