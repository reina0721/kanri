---
name: dokidoki-contract-and-adr
description: Use when changing HTTP routes, OpenAPI specs, configuration keys, storage descriptor/driver slots, or persisted datastore schemas in dokidoki, or when authoring, promoting, superseding, or closing proposals and ADRs in backend/docs/.
---

# DokiDoki 契约表面演进与五维文档决策闭环工作流

将 `deepseek-harness` 的持久化变更确认、升级指南与 Agent Notes 决策管理融合进 `dokidoki` 的 `backend/docs/{architecture,specs,guides,plans,changelog}/` 单真源体系。标准骨架模板见 [plan-and-adr-skeletons.md](templates/plan-and-adr-skeletons.md)。

## 1. 契约、配置与持久化表面锁核验闭环

凡修改了 `extension.json`（路由、配置键、`storage.descriptors`、`storage.drivers`）、`openapi.yaml` 或持久化结构体（`ds` 标签或 `internal/store` 中的 `json` 持久化字段）：

1. 在 `backend/` 下运行表面检查（详情见 [surfacecheck README](../../../backend/tools/surfacecheck/README.md)）：
   ```sh
   make surface-check
   ```
2. **兼容增量变更**（新增可选字段、新路由、新扩展、新驱动或新存储描述符）：
   - 运行 `./tools/go --fast run ./tools/surfacecheck record` 更新 `backend/docs/specs/surface-lock.json`，并在同一提交入库。
3. **破坏性删改或重命名**（删改已发布路由、删改环境变量、删改存储描述符/驱动槽位、删改或重命名已有持久化字段）：
   - 评估**双向读写与回切安全**（新进程读旧库文档、回切到旧二进制后读新写入文档是否安全）；
   - **必须在引入破坏性变更的同一次提交中**新建 `backend/docs/changelog/upgrades/v<版本>-<主题>.md`（≤500 词，依次含 `## 变更`、`## 迁移`、`## 回切与双向兼容`）；
   - 执行 `./tools/go --fast run ./tools/surfacecheck record -upgrade-guide docs/changelog/upgrades/v<版本>-<主题>.md` 完成确认。

## 2. 一事一文件：防并发冲突的提案与 ADR 流转

**严禁在集中式单一大文件里堆砌各分支在途提案**（会导致多 Worktree 合并必冲突）：

1. **动工前提案（`backend/docs/plans/YYYY-MM-DD-<topic>.md`）**：
   - 顶部标注 `Status: proposed` 或 `Status: active`；
   - 必填六节：`## Problem`、`## Proposal`、`## Write & Seam Scopes`、`## Alternatives considered`、`## Verification`、`## Risks`。
2. **收官转正与核销闭环（同一收官提交原子完成）**：
   - 将已交付的**当前态机制与契约**原位更新至 `backend/docs/architecture/` 或 `backend/docs/specs/`（仅陈述当前现实，不写新旧对比流水账）；
   - 若该决策的权衡与被否决方案具有长期指导价值，转入 `backend/docs/changelog/adr/YYYY-MM-DD-<topic>.md`（`Status: implemented`，将未来时 `Proposal` 改写为现在时 `## Decision` 与 `## Consequences`，严禁残留 `## Migration plan` 等规划期标题）；纯机械调整无需留 ADR；
   - 若提案经评估被否决、但能防止后人重踩极具诱惑力的架构误区，转入 `backend/docs/changelog/adr/YYYY-MM-DD-<topic>.md` 并标注 `Status: rejected — <一句话否决核心原因>`；
   - **删除原 `plans/YYYY-MM-DD-<topic>.md` 临时提案文件**并修复入站链接。
3. **取代性（Supersession）强制检查**：
   - 每次新增 ADR 时，检索 `backend/docs/changelog/adr/` 中同主题旧记录：若完全取代，将旧记录独有的有效依据并入新记录并清理旧文件；若部分取代，双向互链并同步更新仍存活的路径事实。

## 3. 文档门禁验收

提交前运行 `make doccheck`，确保落位、骨架、字数预算与所有相对链接/行号锚点 `issues: 0`。
