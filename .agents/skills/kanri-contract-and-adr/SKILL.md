---
name: kanri-contract-and-adr
description: >-
  Use when changing HTTP routes, OpenAPI specs, config keys, storage descriptors or
  drivers, or persisted ds-tagged schemas in Kanri, or when authoring, promoting,
  superseding, or closing proposals, multi-document project_plan epics, and ADRs.
---

# Kanri 契约表面演进、提案专题与五维文档决策闭环工作流

统一维护对外契约表面锁定、单点提案与大型多文档规划流转，以及 `backend/docs/{architecture,specs,guides,plans,changelog}/` 与各客户端工作区 `docs/` 的常驻真源同步。标准骨架模板见 [plan-and-adr-skeletons.md](templates/plan-and-adr-skeletons.md)。

## 1. 契约、说明书、配置与持久化表面锁核验闭环

凡修改 `extension.json`（路由、能力、配置键、`storage.descriptors`、`storage.drivers`）、HTTP 传输层 DTO / 鉴权 / 错误码、`openapi.yaml` 或持久化结构体（`ds:"..."` 字段与索引），按 [context-ripple-and-sync](../context-ripple-and-sync/SKILL.md) 穿透同步：

1. **同步规范、就近说明书与客户端派生类型**：
   - 触碰 HTTP 或流式接口行为、字段、权限码或错误码时，按 [api-contract-and-usage-design](../api-contract-and-usage-design/SKILL.md) 同步更新本叶实心 `openapi.yaml`、同目录 `README.md` 与 [`http-and-auth.md`](../../../backend/docs/specs/http-and-auth.md)；触碰多存储拓扑或持久契约时同步更新 [`storage-topology-and-datastore.md`](../../../backend/docs/specs/storage-topology-and-datastore.md)；
   - 刷新聚合 OpenAPI 后，在 `web/` 与 `console/` 同步运行 `pnpm run api:generate`（若触碰 `GET /api/v1/site/config`，同步在 `web/` 运行 `pnpm run site-config:generate`），避免在客户端手抄影子 DTO。
2. **运行表面锁检查**（说明见 [surfacecheck README](../../../backend/tools/surfacecheck/README.md)）：
   ```sh
   make surface-check
   ```
   - **兼容增量变更**（新增可选字段、新路由、新扩展/驱动/描述符）：运行 `./tools/go --fast run ./tools/surfacecheck record` 更新 `backend/docs/specs/surface-lock.json` 并同提交入库；
   - **破坏性删改或重命名**（删改已发布路由、配置键、存储槽位或既有 `ds:` 持久化字段）：先评估新旧二进制双向读写与回切兼容性，在同一提交中新建 `backend/docs/changelog/upgrades/v<版本>-<主题>.md`（≤500 词，依次包含 `## 变更`、`## 迁移`、`## 回切与双向兼容`），并运行：
     ```sh
     ./tools/go --fast run ./tools/surfacecheck record -upgrade-guide docs/changelog/upgrades/v<版本>-<主题>.md
     ```

## 2. 提案、多文档专题（`project_plan/`）与 ADR 流转

避免在单一集中式草稿文件里堆砌各分支在途提案造成合并冲突：

1. **单模块轻量提案（`backend/docs/plans/YYYY-MM-DD-<topic>.md`）**：
   - 顶部标注 `Status: proposed` 或 `Status: active`；
   - 包含六个核心小节：`## Problem`、`## Proposal`、`## Write & Seam Scopes`、`## Alternatives considered`、`## Verification`、`## Risks`。
2. **跨端或复杂架构改革专题（`project_plan/<topic>/`）**：
   - 当改造跨越多个子系统或包含多波次架构演进时，在 `project_plan/<topic>/` 下建立主索引 `README.md` 与多份专题子文档（现状实证审计、内核/契约架构、各端重构方案、分波次迁移与回退门禁），不把复杂系统工程硬塞进单份文件。
3. **收官转正与取代性整理**：
   - 功能或波次交付后，将**当前态架构与协议事实**原位更新至 `backend/docs/{architecture,specs,guides}/` 或对应工作区 `docs/architecture/`（采用现在时陈述当前现实，不留新旧对比流水账）；
   - 具有长期权衡参考价值的决策沉淀为 `backend/docs/changelog/adr/YYYY-MM-DD-<topic>.md`（`Status: implemented`，用现在时写 `## Decision` 与 `## Consequences`，不残留 `## Proposal` 或 `## Migration plan` 等规划期标题；被否决但有警示价值的方案记 `Status: rejected — <一句话核心原因>`），并在完全取代旧 ADR 时合并有效依据、清理旧文件，部分取代时双向互链；
   - 单点提案收官后删除原 `backend/docs/plans/YYYY-MM-DD-<topic>.md` 临时文件并同步修正入站链接。

## 3. 文档门禁验收

提交前在 `backend/` 下运行 `make doccheck`，确认文档落位、骨架、字符预算及全仓相对链接与锚点 `issues: 0`。
