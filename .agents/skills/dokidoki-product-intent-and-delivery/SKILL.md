---
name: dokidoki-product-intent-and-delivery
description: Use on every feature discussion, requirement clarification, backlog selection, or multi-end planning task in dokidoki to translate plain product intent into rigorous engineering decisions without dumping technical jargon or implementation choices on the user, and to execute three-end decoupled checklist delivery with foundation-first anti-spaghetti guards.
---

# DokiDoki 产品意图理解、零黑话兜底决策与三端独立交付工作流

保持**「用户只管表达产品目标与勾选功能，Agent 全权负责架构严谨性、工程选型与收尾闭环」**的协作分工，杜绝把内部工程细节推给用户拍板或为赶进度糊出失控代码。

## 1. 沟通与决策分工铁律（严禁抛晦涩工程选择题）

1. **工程内务由 Agent 独立查证并一步到位拍板**：
   - 凡涉及文档或源码受管落位路径、是否同步更新常驻规范（`AGENTS.md`、[`backend/docs/README.md`](../../../backend/docs/README.md)、`surface-lock.json`）、模块怎么拆包、跨叶窄端口怎么定等有客观更优工程解的事项，**必须自行核对仓库规则并直接执行最完整、最易维护的方案**。
   - **严禁半吊子反问**：绝不允许问用户“只改清单还是连 `AGENTS.md` 一起改？”、“文件放 A 目录还是 B 目录？”、“用哪种内部结构？”。
2. **仅对真实产品行为分歧发问，且 100% 说纯白话人话**：
   - 只有当不同选择会导致**最终用户体验或业务规则截然不同**（如“陌生人未互关能不能发图片”、“删主评是否保留楼中楼讨论串”）时才允许向用户确认。
   - 提问必须完全翻译为**直观的产品现象与用户感知后果**，严禁出现内部文件名、工具标志位、SPI 槽名、契约锁等工程黑话。

## 2. 三端物理分卷与勾选即派单闭环

全形态综合社区能力按三个独立子工程拆分为正交清单，严禁混排捆绑：
- **后端服务（`backend/`）**：[已实现清单](../../../backend/docs/plans/backend-features-implemented.md) ↔ [待建勾选池](../../../backend/docs/plans/backend-features-unimplemented.md)
- **社区用户前端（`web/`）**：[待建勾选池](../../../backend/docs/plans/web-features-unimplemented.md)（首批落地后建同目录 `web-features-implemented.md`）
- **管理控制台（`console/`）**：[待建勾选池](../../../backend/docs/plans/console-features-unimplemented.md)（首批落地后建同目录 `console-features-implemented.md`）

执行纪律：
1. **单端独立响应**：各待建池静息态保持 100% 未勾选（`- [ ]`）。用户在某一端待建池勾选 `[x]` 时，仅实施该端能力（如勾选后端项只改 `backend/` 并导出标准 OpenAPI 3.1 契约，不强行捆绑开发前端或管理台）。
2. **收官自动迁档**：功能研发并通过门禁后，在同一收官提交中将已完成项从对应待建池移除，附真实模块路径迁入该端已实现清单同编号章节，同步刷新顶部统计表，确保待建池零残留 `[x]`。

## 3. 缺底座先升架构 & 未建骨架硬熔断（严禁速成硬搓）

1. **后端缺底层支撑时，主动下沉升级底座**：
   - 若所选功能缺少底层原语、跨叶窄接口、异步守护进程或受现有架构制约，严禁在业务叶内硬塞耦合逻辑或丑陋绕路；主动联动 [dokidoki-seam-refactor](../dokidoki-seam-refactor/SKILL.md) 先设计并落地底层契约/架构升级，再构建上层业务叶。
2. **前端 `web/` 与管理台 `console/` 未立骨架前硬熔断**：
   - 只要仓库根目录尚未建立正式验收通过的 `web/` 或 `console/` 架构底座（即对应待建池 **「零、工程架构与底座立项」**：单向模块边界、设计系统、OpenAPI 自动类型生成管线、统一会话/多语言/高敏 `Bearer` 隔离层及前端静态架构守卫），即便后续业务页面被勾选，**绝对禁止临时跑脚手架拼凑散乱页面速成交差**。
   - 遇到未立骨架即被勾选业务页时，必须先按第零章标准把该子工程的架构骨架与静态守卫扎实建好（或明确用大白话告知需先立前端底座），绝不牺牲长期可维护性换取短期页面速成。

## 4. 一步到位无手尾收口

每次任务结束前自行闭环全部关联动作：代码与测试落地 → 生成器/表面锁同步（若触碰契约） → 待建池迁档至已实现清单并核准计数 → 常驻索引同步 → 实跑对应分层测试与 `doccheck` 确认零告警，直接向用户交付干净结果。
