---
name: kanri-prose-and-cot-hygiene
description: >-
  Use in Kanri when writing, editing, reviewing, or cleaning comments, Go docstrings,
  READMEs, specs, guides, or skills to eliminate AI chain-of-thought (CoT) leakage,
  enforce Kanri brand spelling, verify operational claims by execution, preserve
  complete contracts under doccheck budgets, and run make doccheck.
---

# Kanri 去 AI 思维链残留与实跑核验文档工作流

保持代码注释与常驻文档始终站在**当前仓库 `HEAD` 的维护者视角**，消除对话过程残渣与失实说明。通用直陈写作与仓库门面结构分别遵循 [direct-technical-writing](../direct-technical-writing/SKILL.md) 与 [repo-facade-design](../repo-facade-design/SKILL.md)，本文件仅承载 Kanri 仓内文档卫生与门禁约束。可疑思维链残留检索正则见 [cot-leakage-probes.md](references/cot-leakage-probes.md)。

## 1. 思维链泄露唯一判准（The One Test）

审阅每一段源码注释、Go 导出注释或常驻文档时只问一个问题：
> **一个只拿到当前 `HEAD` 仓库、没有任何历史聊天记录、PR 评论或未提交草稿的工程师，能否解析其中每一处引用并独立验证每一句断言？**

凡不能解析或依赖对话上下文才读得懂的表述，保留其中的客观契约命题并改写为现在时，删除其余会话叙事：
- **删悬空会话编号**：禁止在源码注释或 `backend/docs/{architecture,specs,guides}/` 中遗留 `(决策 7)`、`审计项 C2`、`方案 §4.1`、`本轮修改`、`本次对话`、`后续 PR` 等悬空引用及无关外部仓库代号；
- **禁历史对比叙事污染当前态**：源码注释与当前态文档不写 `以前用 X，现在改成 Y`，一律改写为现在时反事实不变量（例如：`若不在此处封存作用域，运行期将逃逸装配句柄`）；历史演进只归口在 `backend/docs/changelog/` 中；
- **删面向评审者的自我辩护**：禁止写 `这里的转换是安全的，因为只是……`——直接陈述成立的前置不变量，或若代码自明则直接删掉注释；
- **删控制流复述与含糊拖延词**：删除“第一步先查库、第二步再返回”式废话注释；将“应该够用”“暂时先这样”替换为精确边界常量或标准 `TODO` 标记。

## 2. Kanri 仓内拼写与语态边界

- **品牌与常量拼写**：人类文档正文品牌名统一拼写为 **`Kanri`**，仅环境变量与全大写常量标识符使用 `KANRI_*`。
- **人机语态隔离**：面向 AI 的内部治理词（`严禁手搓`、`连坐`、`防白升维`、`反堆积`、`假守卫`）仅允许出现在 `.agents/` 内，对外人类文档一律使用冷静客观的契约句式。

## 3. 实跑核验（Test, Do Not Assume）

凡在 `README.md`、`guides/`、`specs/` 或 `SKILL.md` 中声称某条命令、标志位、默认配置值、错误码或平台行为：
1. **必须在当前工作树亲手运行该命令或核对权威源码声明**；
2. 严禁凭记忆或类比相邻扩展猜测参数名；无法在本地复现（如缺外部数据库或 Windows 原生环境）时明确写出验证归属（如对应测试文件或 CI 任务），绝不把猜测写成既定事实；
3. 路由表、配置键表等可由 `extcatalog` 生成的清单，在普通文档中链接真源或生成命令，不手抄易腐化的静态巨表。

## 4. 删繁不减义与门禁验收（Preserve Complete Propositions）

精简文档以满足 [budgets.json](../../../backend/tools/doccheck/budgets.json) 字符预算时，动笔前先列出原段落包含的全部技术命题（主体、动作、触发条件、时序、否定性保证、失败后果与资源归属），确保压缩字数后**零契约事实丢失**。完成后在 `backend/` 下运行 `make doccheck` 确认 `issues: 0`。
