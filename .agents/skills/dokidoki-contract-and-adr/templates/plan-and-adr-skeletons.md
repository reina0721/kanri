# 提案、ADR、升级指南与复盘标准骨架模板

以下模板由 [dokidoki-contract-and-adr](../SKILL.md) 与 [dokidoki-perf-and-postmortem](../../dokidoki-perf-and-postmortem/SKILL.md) 引用，并受 [governance.mjs](../../../../backend/tools/doccheck/governance.mjs) 自动化门禁校验。

## 1. 在途提案模板（`backend/docs/plans/YYYY-MM-DD-<topic>.md`）

```markdown
# Plan: <简明主题>

Status: proposed

## Problem

独立于解法陈述动机、现状瓶颈与不变量约束。

## Proposal

拟实施的契约、模块职责与关键数据流。

## Write & Seam Scopes

- Write Scopes: `backend/...`
- Frozen Scopes: `backend/contracts`
- Touched Seams: `none`（或列出能力键）

## Alternatives considered

- **备选方案 A**：为何落选的具体工程代价。

## Verification

可观测的验收条件与必跑门禁命令。

## Risks

潜在回切风险与有意放弃的范围。
```

## 2. 已决架构记录模板（`backend/docs/changelog/adr/YYYY-MM-DD-<topic>.md`）

```markdown
# ADR: <简明决策名>

Status: implemented

## Problem

促使做出该结构性决策的真实问题。

## Decision

以现在时陈述当前实际交付的架构边界、所有权与不变量（禁留未来时规划章节）。

## Alternatives considered

- **备选方案 A**：被否决的具体原因（防止后续重复争论）。

## Consequences

该决策带来的收益、持续维护代价及锁定该行为的守卫测试。
```

（若为否决记录，第三行写 `Status: rejected — <一句话否决原因>`，保留 `## Problem` 与 `## Alternatives considered`。）

## 3. 破坏性变更升级指南模板（`backend/docs/changelog/upgrades/v<ver>-<item>.md`，≤500 词）

```markdown
# <变更表面名称>

## 变更

旧行为/字段与新行为/字段的精确对照及受影响进程。

## 迁移

按顺序写出精确配置键、脚本或操作命令及核验成功的方法。

## 回切与双向兼容

新旧版本并存或紧急回退旧二进制时的数据读写兼容性与前置保留条件。
```

## 4. 逃逸缺陷复盘模板（`backend/docs/changelog/postmortem/NNNN-<topic>.md`）

```markdown
# Postmortem NNNN: <一句话故障现象>

## 执行摘要

30 秒读懂：什么坏了、直白根因是什么、为什么现有门禁放过了它、长期教训是什么。

## 根因与逃逸路径

故障触发机制及单元/契约/架构守卫未能拦截的具体盲区。

## 永久防护措施

本次新增的 `tests/arch` 守卫、回归用例或 Skill 规则路径。
```
