---
name: kanri-prose-and-cot-hygiene
description: >-
  Use in Kanri when writing, editing, reviewing, or cleaning comments, Go docstrings,
  READMEs, specs, guides, project_plan docs, or skills to eliminate AI chain-of-thought
  (CoT) leakage, keep Kanri brand spelling consistent, verify operational claims by
  execution, preserve complete contracts under doccheck budgets, and run make doccheck.
---

# Kanri 去 AI 思维链残留与实跑核验文档工作流

保持代码注释与常驻文档始终站在**当前仓库 `HEAD` 的维护者视角**，消除临时会话叙事与未经验证的参数猜测。通用直陈写作与仓库门面结构分别遵循 [direct-technical-writing](../direct-technical-writing/SKILL.md) 与 [repo-facade-design](../repo-facade-design/SKILL.md)。可疑残留检索模式见 [cot-leakage-probes.md](references/cot-leakage-probes.md)。

## 1. 思维链泄露判准（The One Test）

审阅每一段源码注释、导出文档注释或常驻规范时核验一个问题：
> **一位只拿到当前 `HEAD` 仓库、没有任何历史聊天记录、PR 评论或未提交草稿的工程师，能否解析其中每一处引用并独立验证每一句断言？**

凡依赖某次对话上下文才读得懂的表述，提取其中的客观契约事实改写为现在时，清理其余会话过程痕迹：
- **清理悬空会话引用**：不在源码注释或常驻架构/规范/指南文档中遗留 `(决策 7)`、`审计项 C2`、`方案 §4.1`、`本轮修改`、`本次对话`、`后续 PR` 等悬空标记或无关外部项目代号；
- **当前态与演进史分流**：源码注释与当前态文档不写 `以前用 X，现在改成 Y`，统一改写为现在时反事实约束（如 `若不在此处封存绑定作用域，运行期会逃逸装配期句柄`）；历史方案演进归口于 `backend/docs/changelog/`；
- **省去自我辩护与控制流复述**：不写 `这里的转换是安全的，因为只是……` 或“第一步查库、第二步返回”式冗余注释——直接陈述前置不变量，代码自明处直接省去注释；将“应该够用”“暂时先这样”替换为明确边界常量或可追踪 `TODO`。

## 2. 品牌拼写与平实技术语感

- **品牌与常量拼写**：文档自然语言正文统一拼写为 **`Kanri`**，环境变量与全大写常量标识符使用 `KANRI_*`。
- **褪去生造黑话与训话口号**：无论面向人类读者的 `README.md` / `docs/` / `project_plan/` 还是面向 Agent 的 `AGENTS.md` / `.agents/skills/`，均使用平实通透的工程因果陈述，不堆砌生僻自造黑话或情绪化口号。

## 3. 实跑与源码核验（Test, Do Not Assume）

凡在 `README.md`、`guides/`、`specs/`、`project_plan/` 或 `SKILL.md` 中描述某条命令、标志位、默认配置值、错误码或平台行为：
1. 对照当前工作树权威源码声明或亲手运行核实，不凭记忆猜测标志位名称；
2. 本地环境暂缺外部组件（如外置数据库副本集或原生 Windows 打包工具）时，明确标注对应测试文件或 CI 验证归属，不将未验证推测写成既定事实；
3. 路由清单、配置字典等可由 `extcatalog` 导出的条目，优先指向真源或生成命令，减少易失步的手工大表抄写。

## 4. 删繁不减义与门禁验收（Preserve Complete Propositions）

精简文档以满足 [budgets.json](../../../backend/tools/doccheck/budgets.json) 字符预算时，先梳理原段落承载的全部技术命题（主体、动作、触发条件、时序、边界保证、异常后果与资源归属），确保精炼表达后**零契约事实丢失**。完成后在 `backend/` 下运行 `make doccheck` 确认 `issues: 0`。
