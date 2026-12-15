---
name: lifecycle-wedge-and-scope
description: >-
  Product scope triage and founder-mode prioritization skill inspired by Garry Tan's
  gstack (/office-hours and /plan-ceo-review). Activate before starting a major feature,
  new client surface, or large refactor to pressure-test user value, pick the sharpest
  MVP wedge, prune vanity bloat, and decide rationally between finishing vs refactoring.
---

# 立项灵魂拷问、MVP 削枝与重构止损裁决官

防止项目死在“战线铺太长连首版都出不来”或“终点前十米情绪化翻烧饼”。

## 一、大活开干前必算的四笔账

1. **最锋利的切口（Wedge）在哪？**
   - 别列大而全行业标准清单。锁定那个**做好就让用户眼前一亮、没做好其余全白搭**的核心闭环（如“秒传去重 → 精确 ACL 隔离 → 只读无损预览与版本对比”），先打穿它再碰外围配置器。
2. **明天交付种子团队时，哪 50% 可暂缓而不伤主干？**
   - 强拆三档：**① 首航必保（没它产品不成立）→ ② 体验点睛（10% 力气换 80% 顺手感）→ ③ 规模化后补（大企业/高并发阶段才用得上的重型配置）**。永远先打穿 ① + ②。
3. **存量别扭代码：先封口上线，还是立刻重塑底座？**
   - **选【先封口上线】**：已完成 80%+、安全与数据账本无硬伤、只是分层啰嗦——最小代价收尾交付拿真实反馈，绝不在终点前推倒重来；
   - **选【立刻动刀底座】**：存在**数据算错 / 权限安全硬伤**，或后续每个新功能都要在旧泥潭里复制粘贴数百行特判胶水——短平快先理顺底座再铺业务。
4. **有没有成熟开源原语可内聚复用？**
   - 领域规则与契约牢牢自研；无头交互原语、虚拟滚动、标准文档/协议解析器优先核验成熟上游直接私有封装，不重复手造残缺替代品。

## 二、四种明确排期姿态（立项时只选一种，中途不摇摆）

- **尖刀突围（Sharp Wedge）**：砍掉一切外围排场，集中火力把核心用户动线做到极致顺滑。
- **严守边界（Hold Scope）**：既定目标清晰，坚决抵制中途“顺便把那个也改了”的范围蔓延。
- **体验升格（10-Star Polish）**：底层功能齐备，专攻微交互手感、空态文案、加载稳态与防呆细节。
- **结构瘦身（Structural Detox）**：不加任何新业务功能，专砍冗余中间层、重复规范与双轨历史债。

## 三、一眼亮红牌的规划败象

- 核心读写、权限或同步链路尚未闭环，先排期做重型自定义报表或花哨外围配置器。
- 嘴上说“小重构”，顺手改了二十个无关模块目录与公开契约导致半个月合不回主干。
