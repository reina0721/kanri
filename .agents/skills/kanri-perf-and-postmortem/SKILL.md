---
name: kanri-perf-and-postmortem
description: >-
  Use when profiling or optimizing Go latency, throughput, allocations, or datastore
  query costs in Kanri, or when writing a postmortem and permanent guard after a subtle
  systemic bug escapes existing tests.
---

# Kanri 证据驱动性能优化与逃逸缺陷复盘工作流

依靠可复现测量证据驱动热点优化，避免凭直觉盲加无界缓存引入生命周期隐患，并将深水区逃逸缺陷沉淀为恰当粒度的自动化防线。测量卡七要素见 [measurement-card.md](references/measurement-card.md)，复盘骨架见 [plan-and-adr-skeletons.md](../kanri-contract-and-adr/templates/plan-and-adr-skeletons.md)。

## 1. 性能优化：先立测量卡再改生产代码

面对性能调优任务，按四步闭环推进：

1. **建立可复现基线与测量卡**：
   - 先填写七要素测量卡（目标操作终点、固定种子合成负载、真实装配入口、冷热计时边界、`b.ReportAllocs()` 稳态留存与瞬时分配、判定阈值、功能不变性用例），不将真实用户数据、线上凭据或本机私有路径放入基准夹具；
   - 修改生产代码前先在同一环境实跑未优化基线，记录命令、硬件环境、`ns/op`、`B/op` 与 `allocs/op`。
2. **单因变量改造与资源归属**：
   - 每次聚焦一个核心因果因子（如消除热路径重复反射/JSON 编解码、收窄 datastore 投影列、采用有界对象复用替代逐请求切片扩容）；
   - 引入缓存或 `singleflight` 时，同步明确**失效触发条件、容量硬上限、调用方独立 `ctx` 取消隔离与宿主停机释放归属**。
3. **端到端复验与回退判断**：
   - 同时重跑局部 `go test -bench`、端到端装配路径、`-race` 与完整功能单测；
   - 若端到端收益不显著、稳态内存无界增长、破坏了 `ctx` 取消/事务隔离/停机排空确定性，或引入的复杂度明显超过实际收益，果断回退保持代码清爽。

## 2. 系统性逃逸缺陷：经「反过度约束三检」沉淀精准防线

当某个缺陷隐蔽性强、现有多层单测与守卫均未拦住、下次重踩排查代价高时，深入防线盲区但避免把偶发局部问题固化成束缚演进的僵化文本检查：

1. **定位防线盲区**：弄清为何单测、契约测试与 `tests/arch` 均放行了该故障（例如测试用手工假构造绕过了真实 `extcatalog` 装配，或忽略了超时信号与退出码正交关系）。
2. **新守卫反过度约束三检**：
   - ① 是否触及**跨模块/跨层真实不变量**？（若仅属单模块内部局部逻辑疏漏，补充行为回归单测即可，不塞进全局 `tests/arch`）；
   - ② 断言的是**公开契约与依赖边界**，而非绑死内部私有文件名、私有函数名或脆弱文本正则；
   - ③ 同时满足**红灯负向对照**（违规样本能被准确拦截）与**正向自由度对照**（合法语法扩展、无障碍适配与内部重构不被误伤）。
3. **归档精炼复盘**：确属系统性机制盲区时，在 `backend/docs/changelog/postmortem/NNNN-<topic>.md` 写入 30 秒可读的执行摘要、根因与逃逸路径及永久防护链接，运行 `make doccheck` 验收。
