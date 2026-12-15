---
name: kanri-contracts-and-delivery
description: >-
  Use in Kanri when changing HTTP routes, OpenAPI specs, config keys, storage descriptors
  or drivers, or persisted ds-tagged schemas; when authoring, promoting, or superseding
  plans and ADRs in backend/docs/; or when selecting and closing out features across the
  four-end checklists (backend, web, console, desktop-win).
---

# Kanri 契约表面锁、ADR 演进与四端清单交付工作流

统一管理对外契约表面锁定、提案/ADR 流转以及四端功能清单勾选闭环。骨架模板见 [plan-and-adr-skeletons.md](templates/plan-and-adr-skeletons.md)。

## 一、契约、配置与持久化表面锁闭环

凡修改 `extension.json`（路由、配置键、`storage.descriptors`、`storage.drivers`）、HTTP DTO/鉴权/错误码、`openapi.yaml` 或持久化结构体（`ds:"..."` 字段与索引），按 [context-ripple-and-sync](../context-ripple-and-sync/SKILL.md) 穿透同步：

1. **同步规范与派生前端类型**：
   - 触碰 HTTP 协议/鉴权/流式安全更新 [http-and-auth.md](../../../backend/docs/specs/http-and-auth.md)；触碰多存储拓扑或持久契约更新 [storage-topology-and-datastore.md](../../../backend/docs/specs/storage-topology-and-datastore.md)；按 [api-contract-and-usage-design](../api-contract-and-usage-design/SKILL.md) 保持 `openapi.yaml` 实心完整；
   - 触碰聚合 OpenAPI 后在 `web/` 与 `console/` 同步运行 `pnpm run api:generate`（若触碰 `GET /api/v1/site/config`，同步在 `web/` 运行 `pnpm run site-config:generate`）。
2. **表面锁检查**（详情见 [surfacecheck README](../../../backend/tools/surfacecheck/README.md)）：
   ```sh
   make surface-check
   ```
   - **兼容增量变更**（新增可选字段、新路由、新扩展/驱动/描述符）：执行 `./tools/go --fast run ./tools/surfacecheck record` 更新 `backend/docs/specs/surface-lock.json` 同提交入库。
   - **破坏性删改或重命名**（删改已发布路由、配置键、存储槽位或既有 `ds:` 字段）：评估新旧进程双向读写与回切安全；**在同一提交中**新建 `backend/docs/changelog/upgrades/v<版本>-<主题>.md`（≤500 词，含 `## 变更`、`## 迁移`、`## 回切与双向兼容`），并执行：
     ```sh
     ./tools/go --fast run ./tools/surfacecheck record -upgrade-guide docs/changelog/upgrades/v<版本>-<主题>.md
     ```

## 二、一事一文件：提案与 ADR 流转

严禁在集中大文件里堆砌各分支在途提案：
1. **动工前提案（`backend/docs/plans/YYYY-MM-DD-<topic>.md`）**：标注 `Status: proposed` 或 `active`，含六必填节（`Problem`、`Proposal`、`Write & Seam Scopes`、`Alternatives considered`、`Verification`、`Risks`）。
2. **收官原子转正与核销**：
   - 将已交付的当前态事实原位更新至 `backend/docs/architecture/` 或 `backend/docs/specs/`（仅现在时，不留新旧对比流水账）；
   - 有长期权衡价值的决策转入 `backend/docs/changelog/adr/YYYY-MM-DD-<topic>.md`（`Status: implemented`，用现在时写 `Decision` 与 `Consequences`，严禁残留 `Proposal`/`Migration plan` 等规划节；否决方案记 `Status: rejected — <原因>`）；纯机械改动不留 ADR；
   - **删除原 `plans/YYYY-MM-DD-<topic>.md`** 并修复入站链接。
3. **取代性检查**：新增 ADR 时检索同主题旧 ADR——完全取代则合并有效依据并清退旧文件，部分取代则双向互链并刷新存活路径。

## 三、四端物理分卷清单与勾选交付闭环

产品能力按四个独立子工程分卷，单次仅响应被勾选端，严禁私自跨端捆绑：
- **后端（`backend/`）**：[已实现](../../../backend/docs/plans/backend-features-implemented.md) ↔ [待建池](../../../backend/docs/plans/backend-features-unimplemented.md)
- **Web 用户端（`web/`）**：[已实现](../../../backend/docs/plans/web-features-implemented.md) ↔ [待建池](../../../backend/docs/plans/web-features-unimplemented.md)
- **管理控制台（`console/`）**：[已实现](../../../backend/docs/plans/console-features-implemented.md) ↔ [待建池](../../../backend/docs/plans/console-features-unimplemented.md)
- **Windows 桌面同步端（`desktop-win/`）**：[已实现](../../../backend/docs/plans/desktop-win-features-implemented.md) ↔ [待建池](../../../backend/docs/plans/desktop-win-features-unimplemented.md)

执行与收口纪律：
1. **缺底座先升级**：所选功能缺底层原语、窄接口或跨端契约支撑时，联动 [kanri-backend-architecture](../kanri-backend-architecture/SKILL.md) 先升底座再写上层，绝不硬塞耦合胶水；
2. **一步到位迁档验收**：研发与门禁通过后，在同一收官提交将已完成项从待建池移入对应已实现清单同编号章节、刷新顶部统计表（确保待建池零残留 `[x]`），同步更新常驻索引并运行 `make doccheck` 确认 `issues: 0`。
