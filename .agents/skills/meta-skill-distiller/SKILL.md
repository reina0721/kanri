---
name: meta-skill-distiller
description: >-
  Universal Nuwa-style deep cognitive distillation and blind A/B contrast verification
  meta-skill (fusing nuwa-skill methodology, Anthropic progressive disclosure, and
  repo-agnostic portability). Activate whenever distilling a new thinker, engineer,
  designer, domain expert, or workflow into a high-fidelity, zero-repeat Agent Skill.
---

# 通用「女娲」深度思维蒸馏与双盲验真母机

本元技能用于把新的技术宗师、产品/设计专家或垂直领域实战方法（如 React 19 渲染内核、Wails/Win32 桌面同步、企业搜索/RAG 等）蒸馏为高信噪比、零重复的 `SKILL.md`。双盲对比打分细则见 [ab-contrast-rubric.md](references/ab-contrast-rubric.md)。

## 第一步：多路穿透采集（挖一手实战，不抄百科）

并发采集目标人物或流派的四类真源：
1. **一手作品、源码与演讲原话**：亲手设计的系统/框架取舍、公开博客与对同行常见误区的批评；
2. **关键拐点的狠心取舍**：性能与通用性、速度与配置丰富度、克制与扩张冲突时，砍掉了什么、死保了什么；
3. **最痛恨的反面典型**：一眼打回的代码或产品坏味道；
4. **适用与失效边界**：这套方法在什么规模或场景下会失效。

## 第二步：三重验证筛骨髓（砍掉 80% 正确的废话）

每条拟写入核心心智模型的准则必须同时通过三筛：
1. **跨场景复现**：在至少两个不同问题中反复出现，不是偶发吐槽；
2. **推断生成力**：面对他从未讨论过的新问题，能据此推演出清晰的拍板方向；
3. **鲜明排他性（核心一筛）**：问一句——**「一个同样聪明但不同流派的专家，这里会不会选完全相反的合法方案？」**
   - 若反面根本没人会选（如“重视安全”“代码要清晰”），信息量为零，立刻删除；
   - 只保留带锋芒的排他性刀法（如“每天触发上百次的操作必须 0ms 零动画”“消费方出现前绝不在提供方提前抽接口”“后台 SPA 零 SSR，由后端 OpenAPI 生成强类型客户端”）。

## 第三步：保留内在张力、解耦旧目录、严禁模板复读

1. **保留真实内在张力**：顶尖大脑往往同时持有对立张力（如上层接口极简直觉 vs 底层运行开销斤斤计较），写清切换条件，防止 AI 走极端。
2. **纯血通用与零重复继承**：
   - 通用大师 Skill **严禁焊死具体仓库的临时目录或私有组件名**，搬到任何同类技术栈项目都能直接使用；
   - **禁止在每个新技能里重复抄写“进场双档开关”或冗长的“主客场交接样板”**——双档开关统一由 `AGENTS.md` 与 `autonomous-thinking-and-breakthrough` 托管，职责边界优先通过顶部 YAML `description` 精确表达，正文仅在两项理念存在真实张力处保留一行边界说明。

## 第四步：直白锋利落盘与渐进披露

1. **戒除 AI 八股腔**：禁用晦涩自造词与空洞官腔，用顶尖主创在白板前给搭档讲戏的大白话写，给出明确数字边界与正反对比。
2. **体积控制防注意力稀释**：YAML `name` 与目录名完全一致，`description` 精准写清触发场景；主文件控制在 **60~120 行高密度干货**（核心底片 + 两难口诀 + 内在张力 + 红牌坏味道），超长清单或案例拆入 `references/<kebab-name>.md`。

## 第五步：双盲 A/B 对比淘汰测试

按 [ab-contrast-rubric.md](references/ab-contrast-rubric.md) 构造 1~2 道真实两难冲突题，对比「不挂该 Skill」与「挂上该 Skill」的输出：若建议实质雷同、仍是四平八稳和稀泥，立刻回炉重挖排他性取舍，直到第一刀砍谁、量化止损线与隐蔽盲区预警一目了然。
