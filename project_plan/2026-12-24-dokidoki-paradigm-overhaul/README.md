# Kanri 全仓架构重塑与器物级体验升级总计划（`2026-12-24-dokidoki-paradigm-overhaul`）

[← 返回专题索引](../README.md) · [返回仓库首页](../../README.md) · [全仓工程文档索引](../../backend/docs/README.md)

> [!IMPORTANT]
> 本计划集中关于 `web/` 文件仓双模编辑、外置 OnlyOffice 降级与跨端视觉分工的早期设定，已被现行权威实施总契约 **[`2026-12-25-feishu-notion-office-paradigm`](../2026-12-25-feishu-notion-office-paradigm/README.md)** 全面吸收并取代；后续架构与功能演进统一以 `2026-12-25` 总契约为准。

Kanri 已完成四象限 Go 微内核、异构多存储拓扑、SHA-256 内容寻址去重、三平面权限引擎（`Teams × RBAC × 12 项细粒度 ACL`）、1C1G 客户端优先 Office 预览与 Windows 双向同步客户端的初期功能闭环。但在快速冲刺完 P0–P3 功能清单后，代码树内部沉淀了显著的**上游模板拼贴遗产、百 KB 级上帝模块、手写影子契约双轨漂移、重型外置数据库测试耦合以及缺乏中层空间编排与首帧光学防线的粗糙前端底座**。

本计划集深入代入 `project-dokidoki` 沉淀的微内核单叶自治哲学、开放式认知与创作者心性体系（`creator-craft-ethos`）、中层界面系统组合（`frontend-system-composition`）、多剧种器物触觉工程（`master-craft-rauno-emil`）及四方契约涟漪对账（`TestContextSyncFacets`），对 Kanri 全仓六个子工程开展自底向上的结构重塑与产品体验跃升。

## 计划分卷矩阵（9 份专题文档）

| 卷号与文档 | 聚焦子系统 | 核心解决的结构性矛盾 |
|---|---|---|
| **总纲**：`README.md`（本文件） | 全仓跨端 | 改革核心目标、五档处置汇总矩阵、演进波次拓扑图与跨卷决策路标。 |
| **卷 01**：[全仓现状实证审计与五档处置台账](01-current-state-audit-and-dispositions.md) | 全仓源码取证 | 基于真实文件体积、依赖方向与契约缺口，对 32 项关键模块逐一给出 `Keep / Supplement / Local Refactor / Redesign / Panoramic Reserve` 实证裁定。 |
| **卷 02**：[Agent 开放式认知体系与全仓文档治理改革](02-agent-cognition-and-doc-governance.md) | `.agents/` · `AGENTS.md` · `doccheck` | 31 项通用/心性/风格技能无损融合、13 项 `kanri-*` 工作流精细化解耦、根级与各子工作区 `AGENTS.md` 版本化自动激活（清退 `.agents/templates/` 模板）、`doccheck` 扩展与后端扩展叶双资产说明书铺开。 |
| **卷 03**：[后端微内核深水区解耦、上帝叶裂变与零外库验证](03-backend-microkernel-and-leaf-autonomy.md) | `backend/` | 拆解 `library/spaces`（>450 KB）与 `runtimeconfig`（75.6 KB）巨型模块、演进四库物理隔离（`jobs.db` 独立）、剥离核心测试对外部 MongoDB/PostgreSQL 的强依赖、落地 `TestContextSyncFacets` 四方 AST 守卫。 |
| **卷 04**：[`web/` 知识工作区架构重塑与器物级交互底座](04-web-workspace-architecture-and-craft.md) | `web/` 底座与设计系统 | 清退 `perber/leafwiki` 与 `shadcn` 118 KB 单体 `index.css` 遗产，演进单向包分层（`host-ports / contracts-sdk / i18n / design-system / app-shell`）、首帧零闪白引导、五语种 `:lang()` CJK 字族、零影子 DTO 与自动化前端架构守卫。 |
| **卷 05**：[知识生产力、可视化优先编辑与 1C1G Office 体验精进](05-knowledge-editing-and-1c1g-office-evolution.md) | `web/` 核心业务与 `officeedit` | 统一 Markdown / CSV·TSV / JSON·YAML·TOML·ENV·Ignore「可视化默认 + 源码无损往返」编辑器外壳、收敛多代冗余 Office 预览器至 `@silurus/ooxml` 单核、打磨外置 OnlyOffice 离线/熔断原位降级及 GitHub 级仓库浏览体验。 |
| **卷 06**：[`console/` 高密度治理控制台去模板化与分层重塑](06-console-governance-workbench-redesign.md) | `console/` | 清退 `satnaing/shadcn-admin` 遗留配置与 **175.5 KB `admin-api.ts` 手写影子 DTO**，建立 `ui <- sdk <- platform <- domains` 显式单向分层、高敏 Step-Up 提权隔离、按域词包分片与百 KB 单体管理页拆解。 |
| **卷 07**：[`desktop-win/` 同步内核解耦、`cli/` 共源与交付流水线](07-desktop-sync-cli-and-delivery-pipeline.md) | `desktop-win/` · `cli/` · `deploy/` · `.github/` | 拆解 `engine.go`（77 KB）跨平台同步内核与 Win32/CFAPI 宿主层、对齐 `cli` / `desktop-win` 机器契约客户端、补齐独立路径 PR CI 架构门禁与无 Docker Desktop 的 WSL 原生联调优化。 |
| **卷 08**：[分波次实施路线、清退台账与四环闭环验收门禁](08-phased-execution-waves-and-verification-gates.md) | 执行治理与验收 | 7 大可独立编译/可回退演进波次（Wave A–Wave G）、精确到文件的历史遗产清退清单、6 项可移除/可替换性破坏实验与四环闭环（Four-Ring Closure）验收标准。 |

## 全局演进波次依赖拓扑

```mermaid
flowchart TB
    WA["Wave A（本轮已就绪基座）\nAgent 44 技能矩阵 + 根级/工作区 AGENTS.md 自动激活 + doccheck 升级"] --> WB["Wave B：后端验证解耦与契约真源\n零外库 SQLite 核心终验 + jobs.db 第四库 + TestContextSyncFacets"]
    WB --> WC["Wave C：后端巨型扩展叶自治裂变\nlibrary/spaces 四子叶解耦 + runtimeconfig 去中心化 + 扩展叶 README 覆盖"]
    WA --> WD["Wave D：web/ 跨宿主单向底座与光学设计系统\nhost-ports + contracts-sdk + 首帧零闪白 + 118KB index.css 解构 + tests/arch"]
    WD --> WE["Wave E：web/ 可视化优先双模编辑与 1C1G Office 单核精进\n统一双模编辑器外壳 + @silurus/ooxml 收敛 + GitHub 级目录/版本体验"]
    WB --> WF["Wave F：console/ 高密度治理工作台重塑\n清退 175KB admin-api.ts 影子 DTO + ui/sdk/platform/domains 单向分层"]
    WC --> WG["Wave G：desktop-win 同步内核抽离、CLI 契约共源与全路径 PR CI 门禁"]
    WE --> WG
    WF --> WG
```

## 五大核心改革准则

1. **彻底褪除上游后台模板拼贴感，按场域立住独立视觉世界**：`web/` 告别 `leafwiki` + `shadcn` 绿灰边框堆砌，建立安静通透、支持三级无框/轻界纵深、主链接热区铺满与子区焦点礼让的知识创作舞台；`console/` 告别 `shadcn-admin` 样板代码，建立零色度明度阶梯、等宽数字对齐与键盘流优先的企业治理工作台。
2. **用单向包边界与 `tests/arch` 静态守卫终结百 KB 上帝文件**：无论后端的 `spaces/handler.go`（101 KB）、前端的 `FolderView.tsx`（85 KB）还是控制台的 `admin-api.ts`（175 KB），均不靠表面拆几个 helper 文件敷衍，而是按**状态所有权与变更轴**重划模块边界，并配齐红灯负向对照静态守卫防止回潮。
3. **单一机器契约派生，零手写影子 DTO**：前后端统一以 OpenAPI 3.1 聚合产物与 `site-config` 机器契约为唯一类型来源，全面清退 `web/src/lib/api/types.ts`（26 KB）与 `console/src/lib/admin-api.ts`（175 KB）中的重复手抄接口。
4. **日常研发零外部重库摩擦，生产部署坚守 1C1G 友好底线**：后端核心全量单测、架构守卫与 `-race` 竞态检测演进为纯 Go SQLite 零 Docker 直跑，外置 PostgreSQL / MongoDB 退为显式适配器门禁；线上运行默认保持纯前端 WASM Office 渲染 + 按需可插拔外置 OnlyOffice 离线无感降级。
5. **每一步可独立编译、可验证、可回退**：所有重构波次按 `stack-0-seam` 接缝先行与四环闭环推进，在旧冗余代码真正被新底座接管并通过端到端验证的同一波次完成物理清退，不留半途双轨烂尾。
