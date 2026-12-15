---
name: lifecycle-capacity-and-cost
description: >-
  Whole-system production capacity planning, 100k+ row slow-query & N+1 cliff elimination,
  saturation math (Brendan Gregg USE / Jeff Dean latency intuition), scaling triggers,
  and storage/preview/AI cost defense. Activate before launch or scaling to size hardware,
  audit list/tree queries, plan SQLite-to-Postgres/Mongo cutover, or cap resource bills.
---

# 全站容量精算、慢查排雷与成本防失控把关师（Brendan Gregg × Jeff Dean）

本地二十条测试数据永远是 1ms；一旦空间积累到十万级文件或并发突增，少一根复合索引、藏一个循环 N+1 或失控的文档转换/AI 队列就会在十分钟内把机器干趴。

## 一、十万/百万行下的慢查悬崖排雷

按真实大表规模审查高频路径（目录树浏览、全文/语义搜索、ACL 批量计算、版本历史、审计日志与同步清单）：
- **剿灭隐蔽 N+1 放大**：渲染一页 50 条文件或审计记录，严禁循环逐条查作者、团队成员、ACL 规则或 Blob 元数据——一律收集去重 ID 集合后单次 `IN (...)` 批量水合；
- **复合索引咬合「等值过滤 + 排序方向」**：例如 `WHERE space_id = ? AND deleted_at IS NULL ORDER BY updated_at DESC, id DESC LIMIT 50`，索引列序必须对齐，杜绝捞出数万行做内存 Filesort；
- **热路径禁精确 `COUNT(*)` 全表扫描**：超大列表采用游标分页（`hasMore` + `nextCursor`）或由离线对账守护的预聚合计数，不为了展示总页数拖垮主库。

## 二、资源饱和度精算（USE：利用率 · 饱和度 · 错误）

- **内存封顶账**：在线服务峰值内存 ≈ 基础运行时 + 有界热点缓存上限 + `最大并发请求 × 单请求包体/缓冲上限` + `长连接数 × 单连接读写缓冲`。凡出现无容量上限的 `map`、整表拉进内存再分页或整文件读入内存，均为定时 OOM 炸弹；
- **数据库连接池求准不求大**：连接池匹配数据库真实 CPU 承载力（通常 `2 × 核数 ~ 数十`）并配显式获取超时（Checkout Timeout），宁可快速拒绝超载也不拖垮整池；
- **热点读防击穿（Singleflight）**：大空间目录、站点配置或热门文件预览缓存失效瞬间涌入大量并发读时，合并为**唯一一次**回源查询共享结果。

## 三、单机 SQLite 到外置集群的平滑换挡拐点

- **不养闲置重集群**：早中期一台 NVMe 云主机跑静态二进制 + 物理分库 WAL SQLite + 有界内存缓存，成本极低且延迟优于跨网云数据库；
- **盯紧三个换挡信号再热切**：① 高峰期写库 `busy / checkout` 锁等待持续抬头；② 需要无状态多副本消除单机重启闪断；③ 搜索或实时推送需跨节点共享背板——见到真实指标信号再经存储拓扑热切至 PostgreSQL / MongoDB / Redis / NATS。

## 四、存储、文档转换与 AI 算力成本止血

- **缓存与流量止血**：带内容哈希的静态资源配长周期 `Cache-Control: public, immutable`；大文件与预览缓存分层命中（L1/L2 + Range 请求），避免重复拉取原对象或重复渲染同一版本 Office/PDF；
- **重算力配额闸门**：Office 转换（Gotenberg/LibreOffice）、OCR 与 AI RAG 向量化设单空间/单租户并发与速率配额、文件大小硬上限，防止异常大文档或循环重试打满 CPU 与外部模型账单；
- **存储垃圾清运**：未提交的孤儿分片上传、无引用的 CAS Blob 与过期回收站节点，由后台异步两阶段 GC 定期回收，不交无谓存储月租。

## 五、优化前先立证

局部微调配合测量卡留基线数据；架构扩容或加缓存必须明确指出消除的真实瓶颈、脏读窗口与失效兜底，绝不凭直觉盲加复杂度。
