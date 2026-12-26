---
name: kanri-product-intent-and-delivery
description: >-
  Use on feature discussions, architecture overhaul planning, backlog checkbox selection,
  or multi-workspace delivery in Kanri to embody full engineering ownership, route
  four-end decoupled feature checklists (backend, web, console, desktop-win) and
  multi-document project_plan epics, keep workspace stacks decoupled, and close verification.
---

# Kanri 多端独立演进、专题规划与交付收口工作流

本文件梳理 `Kanri` 仓库内产品需求落地、大型跨端重构专题规划与四端功能清单流转规程。底层求真推演与共同主创心性分别遵循 [autonomous-thinking-and-breakthrough](../autonomous-thinking-and-breakthrough/SKILL.md) 与 [creator-craft-ethos](../creator-craft-ethos/SKILL.md)。

## 1. 主创级工程闭环与产品分水岭沟通

1. **工程与交互细节一步办妥**：对文档归档、目录索引同步、模块边界切分、窄接口设计、视觉微交互打磨与过时守卫升级等工程职责内的事务直接完整闭环，不把内部目录怎么放、索引更不更新等细碎实现问题拆成选择题推回给用户。
2. **仅在外部产品承诺分水岭坦诚探讨**：当存在两条截然不同的产品路线或会影响外部兼容性契约时，给出带清晰因果推演与主推倾向的直观对比，沟通中使用自然平实的人类语言，不堆砌私有工具标志或内部术语标签。

## 2. 大型架构演进专题（`project_plan/<topic>/`）与日常单点提案分流

按任务复杂度采用匹配的规划载体，避免把庞大跨端架构改革硬塞进单份文件：

- **跨工作区或深水区大面积重构专题（`project_plan/<YYYY-MM-DD-or-kebab-topic>/`）**：
  - 当任务涉及多子系统架构重塑、设计系统换代、上帝模块裂变或多波次演进时，在仓库根级 `project_plan/<topic>/` 下建立**多文档专题目录**：以 `README.md` 作为总纲路标，按现状实证审计、子系统目标架构、专项能力设计、分波次实施与回退验收拆分为职责单一的多份详尽计划文档，全套纳入 `make doccheck` 链接与写作治理；
  - 方案设计阶段遵循先文档定界、不混改生产业务代码的节奏，待路线共识清晰后按波次推进四环闭环实施。
- **日常单点后端特性提案（`backend/docs/plans/YYYY-MM-DD-<topic>.md`）**：
  - 单一后端接口或局部持久契约演进，按 [kanri-contract-and-adr](../kanri-contract-and-adr/SKILL.md) 走轻量单文件提案，收官时转正入常驻规范或 ADR 并清理临时提案。

## 3. 四端分卷清单与多工作区独立选型边界

仓库功能清单按四个业务交付端分卷维护（`cli/`、`deploy/` 与 `dev-scaffold/` 随对应契约与交付波次联动）：
- **后端服务（`backend/`）**：[已实现清单](../../../backend/docs/plans/backend-features-implemented.md) ↔ [待建勾选池](../../../backend/docs/plans/backend-features-unimplemented.md)
- **Web 知识工作区（`web/`）**：[已实现清单](../../../backend/docs/plans/web-features-implemented.md) ↔ [待建勾选池](../../../backend/docs/plans/web-features-unimplemented.md)
- **管理控制台（`console/`）**：[已实现清单](../../../backend/docs/plans/console-features-implemented.md) ↔ [待建勾选池](../../../backend/docs/plans/console-features-unimplemented.md)
- **Windows 桌面同步端（`desktop-win/`）**：[已实现清单](../../../backend/docs/plans/desktop-win-features-implemented.md) ↔ [待建勾选池](../../../backend/docs/plans/desktop-win-features-unimplemented.md)

协同与解耦边界：
1. **单端勾选独立响应**：待建池常态保持未勾选（`- [ ]`）；当某一端待建项被勾选 `[x]` 时，聚焦落地该工作区能力并在收官时附模块路径迁入对应已实现清单、校准统计表。
2. **缺底座先补接缝**：当上层功能缺少底层共享原语、跨叶窄接口或宿主端口支撑时，联动 [kanri-seam-refactor](../kanri-seam-refactor/SKILL.md) 先夯实底座契约，不在业务视图或巨型 handler 中硬塞特判补丁。
3. **各客户端场域与架构独立**：`web/`（面向日常阅读、可视化创作与多格式预览的知识舞台，见 [`frontend/AGENTS.md`](../../../frontend/AGENTS.md)）、`console/`（面向组织治理与异构多存储编排的高密度工作台，见 [`console/AGENTS.md`](../../../console/AGENTS.md)）与 `desktop-win/`（面向原生文件系统同步与托盘交互，见 [`desktop-win/AGENTS.md`](../../../desktop-win/AGENTS.md)）仅通过机器接口契约衔接，内部架构分层与视觉器物气质各司其职、互不串味。

## 4. 无遗留收口检查

每次交付结束前按目标环境完成闭环验证：代码与测试通过 → 机器契约派生与 `make surface-check` 同步（若触碰公开表面） → 清单或专题进度核准 → 关联文档与 `make doccheck` 零告警。
