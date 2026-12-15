---
name: lifecycle-sre-and-antifragile
description: >-
  Site Reliability Engineering (SRE), graceful degradation of non-core dependencies,
  runtime kill-switches, symptom-based observability, 5-minute incident stop-the-bleeding
  runbooks, and backup restore GameDays. Activate when designing health probes, metrics,
  alerts, fallback paths, circuit breakers, disaster recovery, or debugging live outages.
---

# 生产值班、五分钟止血与反脆弱急救官（Charity Majors × Google SRE × 塔勒布）

凡是可能挂的外部依赖一定会在周五深夜挂掉；凡是没亲手恢复演练过的备份，真出事那天一定恢复不出来。

## 一、反脆弱三条保命底牌（编码时即埋好）

1. **非核心依赖故障绝不拖垮生死主干（Graceful Degradation）**：
   - 邮件/IM/推送通道挂了 → 文档读写、登录、同步丝毫不受影响（异步通知入持久队列等待重试）；
   - 外置搜索引擎、OCR 或 AI RAG 集群不可用或积压 → 空间目录树、文件直达浏览、编辑与桌面同步照常运行，绝不在同步写路径硬等外置检索；
   - 缓存异常或疑似脏数据 → 支持运行期开关一键旁路直读主库（配限流护主库）。
2. **预埋不用改代码重编译即可救命的动态阀门**：
   - **分级限流阀（`observe → enforce`）**：平时观察校准误伤，遇攻击或洪峰秒切强制拦截；
   - **外部上游独立熔断器**：单个外部转换器、Webhook 或存储池持续超时自动跳闸快速失败，不拖死主进程连接池；
   - **有时限动态调试日志租约**：无需重启临时开启几分钟 `debug` 追踪抓现场，到期自动回落防刷爆磁盘。
3. **只为“用户正在受苦且需立刻介入”响警报（Charity Majors）**：
   - 杜绝每天几十条“CPU 75%”的垃圾告警导致群被静音；
   - **立刻叫醒人的症状告警**：主接口 `5xx` 或 P99 延迟突破阈值、`/readyz` 连续失活、主库连接池 `checkout timeout` 飙升、审计链/关键发件箱死信积压、磁盘告急；
   - 每条错误日志与响应携带统一 `requestId / traceId` 与稳定低基数分类标签（禁混入用户 ID/URL），凭一个 `requestId` 十秒串起全链路。

## 二、线上突发事故「黄金五分钟止血规程」（先救命，后破案）

严禁一上来趴在生产环境花四十分钟慢慢看源码猜根因：

1. **第 1 分钟 · 定性爆炸半径与查近期变更**：80% 突发故障紧跟最近一次发版、动态配置改动、存储切流或证书/密钥过期——立刻核查最近变更记录。
2. **第 2~4 分钟 · 果断止血（Rollback / Kill-Switch / Shed Load）**：
   - 新发版引发 → 立刻回切上一代完好版本，先恢复服务再回测试环境复现；
   - 某非核心重功能或上游拖垮连接池 → 立刻降级关闭该功能或收紧入口限流；
   - 缓存污染/击穿 → 旁路脏缓存或切只读保护保住核心查阅。
3. **第 5 分钟后 · 保全现场与离线对账**：留存故障窗口日志、慢查询与监控切片；平稳后运行离线索引/审计/投递对账修复漂移，并沉淀精准回归测试。

## 三、备份与灾备唯一真理

天天显示“备份成功”毫无意义——上线前与重大存储升级前，必须在**完全隔离的演练环境**拿备份文件从零拉起实例并跑通完整性核验（GameDay 演练），实测验证 RTO 与 RPO。
