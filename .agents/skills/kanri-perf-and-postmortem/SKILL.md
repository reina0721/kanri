---
name: kanri-perf-and-postmortem
description: >-
  Use in Kanri when profiling or optimizing Go latency, throughput, allocations, or
  datastore query costs using a reproducible measurement card, or when writing a
  systemic escaped-bug postmortem and anti-overconstraint guard under backend/docs/changelog/postmortem/.
---

# Kanri 测量卡性能优化与逃逸缺陷复盘工作流

测量卡七要素见 [measurement-card.md](references/measurement-card.md)，复盘骨架见 [plan-and-adr-skeletons.md](../kanri-contracts-and-delivery/templates/plan-and-adr-skeletons.md)。

## 一、性能优化：未立测量卡不动生产代码

1. **基线与测量卡**：填写七要素测量卡（零真实用户数据、线上凭据或本机私有路径进基准夹具），改码前在同环境记录未优化基线命令、硬件、`ns/op`、`B/op` 与 `allocs/op`。
2. **单因变量改造**：每次只改一个因果因子（如消热路径反射/JSON 编解码、收窄 datastore 投影字段、有界复用替逐请求扩容）；若引入缓存或 `singleflight`，必须同时具备显式失效条件、容量硬上限、独立 `ctx` 取消隔离与宿主停机归属。
3. **端到端复验与一票否决**：同时复跑 `go test -bench`、端到端装配路径、`-race` 与功能单测；若端到端收益消失、稳态内存上涨、破坏 `ctx` 取消/事务隔离/停机排空，或复杂度远超收益，直接回退。

## 二、系统性逃逸缺陷：经「反过度约束三检」沉淀精准防线

面对隐蔽性强、现有多层门禁均漏放且下次排查代价高的缺陷，不把偶发局部问题焊死成“伤疤守卫”：

1. **追问防线盲区**：定位单测、契约测试与 `tests/arch` 全部放行的具体根因（如手写假构造绕过 `extcatalog` 装配，或未校验退出码与超时信号正交关系）。
2. **执行新守卫反过度约束三检**：
   - ① 是否触及**跨模块/跨层真不变量**？（仅属单模块局部逻辑疏漏只补行为回归单测，不塞全局 `tests/arch`）；
   - ② 断言的是**公开契约与依赖边界**，而非锁死私有文件名、函数名或粗糙文本正则？
   - ③ 是否同时通过**红灯负向对照**（违规必拦）与**正向自由度对照**（合法内部演进不被误伤）？
3. **归档极简复盘**：确属系统性盲区时，在 `backend/docs/changelog/postmortem/NNNN-<topic>.md` 写入 30 秒可读的执行摘要、根因与逃逸路径及精准守卫链接，运行 `make doccheck` 验收。
