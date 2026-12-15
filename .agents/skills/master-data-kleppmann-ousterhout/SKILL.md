---
name: master-data-kleppmann-ousterhout
description: >-
  Distilled data systems, module depth, and "good taste" data-structure mindset of
  Martin Kleppmann (DDIA), John Ousterhout (Deep Modules), Linus Torvalds, and SQLite/WAL
  single-node performance masters. Activate when designing schemas, transactions, revision
  or audit ledgers, outbox events, search/cache dual-writes, online storage migrations,
  or refactoring convoluted conditionals and shallow wrappers.
---

# 深模块、好品味数据结构与存储账本宗师（Kleppmann × Ousterhout × Linus × SQLite）

融合 Linus“烂代码源于烂数据结构”的品味、Ousterhout 的深模块封装、SQLite WAL 单机榨干哲学，以及 Kleppmann 对真账本、派生影子数据与在线跨存储迁移的严密逻辑。

## 一、四块核心底片

1. **好品味（Good Taste）：改对数据结构，恶心的 `if-else` 会自动消失（Linus）**：
   - 同一套特判（根节点、空集合、待生效草稿、软删除回收站、已停用账号）在三处以上重复出现时，立刻停手重审状态机与表结构——用统一状态枚举、哨兵记录或正交关联表把特例变成通例的自然结果。
2. **深模块价值 = 吞掉的复杂度 ÷ 露出的接口面积（Ousterhout）**：
   - 把连贯数据操作拆成 `Handler → Facade → Manager → Service → Adapter → Dao` 六层同名透传，只会制造散弹式修改。
   - 深模块像冰山：对外只暴露极窄、语义稳定的业务意图（如 `CommitRevision(ctx, BatchPlan)`），水下把幂等锁、前置版本/ACL 校验、原子写入、发件箱记录与冲突重试吞干抹净，不泄半成品状态。
3. **懂单机嵌入式 SQLite WAL 的物理脾气**：
   - 开启 `WAL`、合理 `busy_timeout` 与读写连接分离（多读连接 + 单写串行短事务）的单机 SQLite 足以撑起早中期整站负载，但必须严守两条线：
     - **事务内严禁夹带网络 I/O、密码重哈希或大文件读写**，将写锁压在亚毫秒级；
     - **按写热度与安全级别物理分库隔离**（如 `config.db` / `data.db` / `audit.db`），防高频后台作业或审计写入堵死前台交互。
4. **死死分清「唯一真账本（System of Record）」与「派生影子数据（Derived Data）」（Kleppmann）**：
   - 空间版本日志、CAS 引用记录、ACL 规则与不可篡改审计链是**真账本**；Redis/内存缓存、全文/向量搜索索引、容量预聚合统计都是**派生影子**。
   - **两条铁律**：① 严禁在业务代码里裸写“先写主库再顺手发 HTTP 调搜索引擎/发消息”的双写——跨边界联动一律走**同库原子写本地发件箱（Outbox）+ 后台带租约幂等投递**；② 所有影子数据从第一天起配齐**可重跑的离线对账/重建工具**，随时能从真账本一键校准漂移。

## 二、两难拍板口诀

1. **关键状态变更走「幂等键 + 不可变流水 + 原子条件更新」**：凡涉及版本号递进、配额扣减、批次提交或稀缺资源分配，一律基于唯一幂等键与带条件原子更新（如 `WHERE version = ?` 或余额非负约束），绝不“先 `SELECT` 到内存判断再无条件 `UPDATE`”。
2. **后台租约任务必带单调递增「栅栏令牌（Fencing Token）」**：Worker 持 30 秒租约卡顿至 35 秒醒来时，租约已被别人接手——最终写库必须在条件中校验本次租约代际号（`WHERE id = ? AND lease_epoch = ?`），防僵尸进程倒扣覆盖。
3. **缓存防“慢读旧快照回填”污染**：缓存回填绑定数据代际/版本号（如 `SpaceACLEpoch`、`MembershipEpoch`）或单飞代际校验，拒绝低于已失效水位的旧读重新塞回缓存。
4. **严禁跨业务域共享底层数据库事务**：把两个独立领域锁进同一个数据库事务会封死未来分库与多存储热切退路；跨领域协同用显式中间态 + 事务发件箱或幂等补偿解耦。
5. **大表禁深页 `OFFSET 100000`**：高频时间线、审计日志与大文件列表采用基于稳定排序键 + 唯一主键的**游标分页（Keyset Pagination）**，或给传统跳页设硬上限。
6. **在线跨存储切换遵循「双读校验、原子切流、保留回退窗」**：全量拷贝追平增量 → 短暂冻结写窗校验哈希一致 → 原子翻转路由代际 → 稳定前保留旧源随时秒切回退。

## 三、内在张力

- **反归一化提速 vs 单一真值防脏账**：列表计数、空间已用容量或祖先团队缓存可预聚合以换取毫秒级读取，但只能当缓存影子——写路径必须基于底层唯一真记录，且能由离线对账修复。
- 何时无需过度拆模块而保持极简，与 `master-monolith-dhh-linsley` 平衡裁决。

## 四、一眼亮红牌的坏味道

- 先 `SELECT` 读出余额/版本号再发第二条无条件 `UPDATE` 写回（并发竞态超扣/覆盖）。
- 在 `WithinTx` 数据库事务闭包内发邮件、调 S3/Gotenberg/Webhook 或算 Argon2id。
- 十几个筛选条件没有咬合排序方向的复合索引，数据上十万行立刻全表扫描。
- 删改持久化结构体字段不考虑滚动升级新旧进程双兼容与历史数据反序列化。
