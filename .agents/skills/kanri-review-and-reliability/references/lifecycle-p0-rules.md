# 微内核生命周期三大 P0 审计细则

配合 [kanri-review-and-reliability](../SKILL.md) 按需加载，定义生命周期与并发审查的可证伪判定标准。

## P0-1：隐式单例与无主可变状态

- **违规特征**：包级可变 `var cache = map[...]...`、`sync.Once` 持有的跨实例连接，或模块加载期启动的后台协程。即使加锁与容量上限，其生命周期仍脱离 `kernel/host` 实例，导致多实例集成测试串台、停机无法回收。
- **例外范围**：纯不可变常量表、无状态纯函数、编译期只读正则表达式。
- **修复要求**：状态收敛进扩展单元构造出的结构体实例，随宿主 `App` 创建与销毁。

## P0-2：请求停止但未等待完全停稳（Quiescence）

- **违规特征**：`Stop` / `Close` 中只调 `cancel()` 或关闭通道便立即返回，后台 goroutine 仍在异步访问内存、临时目录或连接池。
- **确定性验证**：在后台协程退出前插入同步观察点，断言 `app.Stop(ctx)` 返回时协程已 100% 退出且零后续写入。

## P0-3：停机排空期底层资源过早释放

- **违规交错模型**：
  1. 在途请求或后台 worker 已在 `Stop` 前准入，正准备在收尾步向 `datastore` / `auditstore` 写最终状态；
  2. 宿主停机时未在 `Unit.Quiesce` 等待其排空或缺少显式拓扑消费边，底层连接池先 `Close`；
  3. 收尾写入因连接已关静默丢失或报错。
- **标准验证夹具**：参照 [defensive_lifecycle_test.go](../../../../backend/tests/arch/defensive_lifecycle_test.go) 的 `TestCleanupDependencySurvivesConsumerFinalDrain`，用双 channel 屏障把消费方卡在最后一次写入前触发 `Stop`，断言底层保持可用且 `Stop` 阻塞至消费方放行后才释放。
