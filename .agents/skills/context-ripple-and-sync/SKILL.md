---
name: context-ripple-and-sync
description: >-
  Universal change-ripple discovery and context co-evolution discipline, independent of
  language or stack. Activate on every micro-tweak, feature addition, module removal,
  contract change, or refactoring to trace and synchronize coupled contracts, colocated
  docs, downstream consumers, topology catalogs, and pluggable verification probes without
  maintaining brittle static checklists.
---

# 变更涟漪感知与上下文协同演进准则（Context Ripple & Sync）

任何规模的改动都不是孤立的文本编辑。本准则以**真实 Diff + 依赖图探针**驱动代码、契约、文档与门禁同步收敛，拒绝往规范里堆砌静态穷举清单。

## 一、动态图谱追踪替代静态穷举

1. **拒绝静态死清单**：持续生长的系统无法事前穷举“改 A 就改 B、C、D”；把特例清单写进文字规范只会随系统演进迅速腐化且漏掉新型重构。
2. **变更即涟漪源（Diff as Ripple Seed）**：动工前与收口前，以真实变更集为起点，借助依赖图、AST 引用、契约生成器与静态检查器由近及远追踪受波及上下文，直至边界收敛。

## 二、五层同心上下文涟漪核查

1. **第一环 · 同源单元内聚环（微调必闭合）**：
   - 检查本自治单元内：**实现代码 ↔ 传输/持久化结构 ↔ 语义错误码与多语言词条 ↔ 单元机器契约与说明 ↔ 回归测试**。
   - 凡字段、默认值、校验阈值、鉴权守卫、权限码、错误码或副作用变化，同一次变更内原子同步。
2. **第二环 · 依赖图与消费闭包环（跨单元必追踪）**：
   - 依据真实静态依赖图、能力绑定、扩展插槽或客户端类型引用（不靠记忆盲猜），双向核查上游前置假设与下游消费模块、异步订阅方及派生前端/客户端 SDK 是否需同步演进。
3. **第三环 · 拓扑注册与全局投影环（增删拆合必对齐）**：
   - 模块、端点、能力、配置键、命令入口或持久化模型发生新增、拆分、合并、重命名或下线时，同步对齐装配清单、表面快照锁、目录索引与能力清单：**新增即入账、移除即净退（零幽灵残留）**。
4. **第四环 · 架构基座与演进账本环（架构重构必收敛）**：
   - 触及内核、公共信封、鉴权管线或核心存储边界时：原位以现在时刷新基座规范（不写新旧流水账）；重大权衡或破坏性变更归档 ADR 与含回切路径的升级指南；跑静态门禁与链接检查一次性扫尾。
5. **第五环 · 开放扩展与防腐化环（引入新维度铁律）**：
   - 每当工程新增一种产物类型或跨文件一致性关系（如新配置 Schema、客户端类型生成管线、异步事件契约）：
     1. **高频同改资产就近放置**（与模块源码同目录内聚，减少跨目录寻址与合并冲突）；
     2. **低频共性规则单点下沉**（收口到唯一公共基座并链接继承）；
     3. **同步规则代码化为可插拔探针**（在静态检查器中注册新检查项并过红灯负向对照，严禁往本 Skill 塞特例文字补丁）。
