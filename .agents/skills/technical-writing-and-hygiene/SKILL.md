---
name: technical-writing-and-hygiene
description: >-
  Unified documentation craft, README facade architecture, code-comment CoT-leakage hygiene,
  and live command verification discipline. Activate when authoring, editing, or reviewing
  any README, architecture doc, specification, operational guide, changelog, Go docstring,
  code comment, or agent skill to enforce direct noun headings, zero meta-commentary or
  marketing fluff, clean top-level layouts, HEAD-only maintainer perspective, and complete
  proposition preservation under doc budgets.
---

# 直陈写作、仓库门面与文档代码卫生准则

本 Skill 合并原直陈写作、门面目录整洁与去 AI 思维链残留三套规则，统一约束人类文档、仓库主页与源码注释。可疑思维链残留检索正则见 [cot-leakage-probes.md](references/cot-leakage-probes.md)。

## 一、直陈式人类文档语感（只述事实，不解说文档自己）

1. **纯名词短标题**：标题直接命名对象、机制或动作（如 `Capabilities`、`Architecture`、`Quick Start`、`Commands`、`Directory Structure`、`Documentation`）。
   - 禁止舞台提示与读者标签（`工程师阅读导航`、`按认知顺序`、`What & Why`）；
   - 禁止口号与时间噱头（`5 分钟快速启动`、`标准五步 SOP`、`铁律`、`硬门槛`、`全景`、`速览`、`守卫矩阵`）；
   - 入口 `README.md` 禁用 `一、二、三、` 公文序号；长期文档标题不硬编码易变阶段计数。
2. **零自我指涉与零过渡废话**：不以“本文档旨在说明…”、“本指南面向…”、“为彻底杜绝过去…”开篇；第一句直陈核心结构或前提。标题自明时下方直接放表格、目录树或代码块。
3. **零营销虚词与人机语态隔离**：禁用 `新一代`、`沉浸式`、`全方位`、`赋能`、`硬核` 等虚词；面向 AI 的刚性口令（`严禁手搓`、`连坐`、`防白升维`、`反堆积`、`假守卫`）仅留在 `.agents/` 内，人类文档改用冷静客观的契约句式。
4. **句式与品牌拼写统一**：一句只陈述一层事实；人类文档正文品牌名统一拼写为 **`Kanri`**（仅环境变量与全大写常量标识符使用 `KANRI_*`）。

## 二、仓库门面与顶层目录整洁

1. **根 `README.md` 五段结构**：
   - 首屏定性区（项目名、平实产品定义、安装/版本入口）→ 架构图（Mermaid 拓扑呈现接入端、服务进程与存储拓扑）→ 核心能力 → 仓库目录结构（各子工程职责与文档直达）→ 快速开始（零外库本地启动与完整验证命令）。
2. **子工程入口（`backend/`、`web/`、`console/`、`desktop-win/`、`cli/`、`deploy/`、`dev-scaffold/` 的 `README.md`）**：
   - 两句以内架构与交付物概述 → 快速开始与常用命令（表格严禁留 `—` 空白缺口）→ 顶层目录结构与一句话职责 → 相关文档链接。
3. **顶层物理目录卫生**：严禁遗留未跟踪编译产物、临时调试文件或重复编排配置；编辑器私有配置收口在点前缀目录（如 `.vscode/`、`.zed/`）并在 `.gitignore` 明确受管或忽略策略。

## 三、源码注释与文档去 AI 思维链残留（The One Test）

审阅每段源码注释、Go 导出文档与常驻规范时只问一题：
> **一位只拿到当前 `HEAD`、没有任何历史聊天记录、PR 评论或未提交草稿的维护者，能否解析其中每处引用并独立验证每句断言？**

不满足即按以下四条清洗，保留客观技术命题并改写为现在时：
- **删悬空会话编号**：清除 `(决策 7)`、`审计项 C2`、`方案 §4.1`、`本轮修改`、`后续 PR` 等对话引用及无关外部仓库代号；
- **禁历史对比污染当前态**：源码注释与 `architecture/`、`specs/`、`guides/` 不写“以前用 X，现在改成 Y”，改写为现在时反事实不变量（历史演进只归口 `changelog/`）；
- **删面向评审者的辩护语与控制流复述**：删掉“这里是安全的因为…”和“第一步查库、第二步返回”式废话；将“应该够用”换成明确边界常量或标准 `TODO`。

## 四、实跑核验与删繁不减义

1. **实跑核验（Test, Do Not Assume）**：文档与 Skill 中声称的每条命令、参数、配置键、错误码或路径，必须在当前工作树实跑验证或核对权威源码；可由生成器产出的大表只链接真源或生成命令，不手抄静态巨表。
2. **删繁不减义（Preserve Complete Propositions）**：压缩文档以满足 [budgets.json](../../../backend/tools/doccheck/budgets.json) 字符预算时，先列清原段落的全部技术命题（主体、触发条件、时序、否定保证、失败后果与资源归属），确保瘦身后**零契约事实丢失**。完成后在 `backend/` 下运行 `make doccheck` 确认 `issues: 0`。
