# v0.2.0 移除外置 Office 在线编辑并默认启用 1C1G 纯前端单核预览

## 变更

- 移除外置在线 Office 编辑器扩展叶 `domains/library/officeedit`、`integrations/onlyoffice` 与接口包 `contracts/infra/doceditor`。
- 下线 4 条关联 HTTP 路由：`POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/office-edit/session`、`POST /api/v1/office-editor/callback/{providerId}/{sessionToken}`、`GET /api/v1/admin/office-editor/status`、`POST /api/v1/admin/office-editor/probe`。
- 移除运行时配置命名空间 `office.editor`、环境变量 `ONLYOFFICE_*` 以及 `GET /api/v1/site/config` 中的 `officeEditor` 投影字段，并从 `deploy/compose/docker-compose.yml` 移除 `onlyoffice` 服务模板。
- 将 `preview.renderer` 默认策略调整为 `conversionStrategy: "client_only"`、`officeClientPrefer: true` 与 `officeClientViewerMode: "always_with_overlay"`，默认由浏览器端 `@silurus/ooxml` 单核承接高保真只读预览与水印防下载罩；DLP `ForceRaster` 密级与 `server_always` 仍保持服务端光栅化 Fail-Closed 路径。

## 迁移

- 升级前无需手工迁移数据库表；存量 `office_edit_sessions` 集合与历史 `office.editor` 配置记录会被新版本安全忽略。
- 若原有部署通过 `--profile office-edit` 启动了 OnlyOffice 容器，升级后停止并移除该容器及 `ONLYOFFICE_*` 环境变量即可。
- 面向在线协同编辑需求，Word / Excel 文件可通过 Web 预览顶栏直接转为原生在线云文档、多维表格或纯前端在线电子表格协同编辑。

## 回切与双向兼容

- 本次移除仅清理外置在线编辑控制面，不改动 `kb_spaces`、`kb_nodes`、`kb_node_versions` 或对象存储 Blob 布局。
- 若需临时回切至 v0.1.x 二进制，可直接替换镜像重启；旧版本将按默认禁用态（`office.editor.enabled = false`）安全启动，已有文档与历史版本零数据损失。
