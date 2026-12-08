# 微内核生命周期三大 P0 审计细则

本参考由 [dokidoki-arch-lifecycle-review](../SKILL.md) 按需加载，定义生命周期与并发审查的可证伪判定标准。

## P0-1：隐式单例与无主可变状态

- **违规特征**：包级可变 `var cache = map[...]...`、`sync.Once` 持有的跨实例连接、或模块加载期创建的后台协程。即使加了 `sync.Mutex` 或容量上限，它的生命周期依然脱离了 `kernel/host` 实例，导致多实例集成测试互相串台、停机无法回收。
- **例外范围**：纯不可变常量表、无状态纯函数、以及编译期固定的只读正则表达式。
- **修复要求**：将状态收敛进扩展单元构造出的结构体实例中，随宿主 `App` 创建与销毁。

## P0-2：请求停止但未等待完全停稳（Quiescence）

- **违规特征**：`Stop` 或 `Close` 中只调用 `cancel()` 或关闭信号 channel 就立即 `return nil`，后台 goroutine 仍在异步访问内存、临时目录或连接池。
- **确定性验证方法**：在测试中于后台协程退出前插入同步观察点，断言 `app.Stop(ctx)` 返回时后台协程已 100% 退出且不再产生任何后续写入。

## P0-3：停机排空期底层资源过早释放

- **违规交错模型**：
  1. 请求或后台 worker 已在 `Stop` 前获准进入执行，正准备在 `defer` 或收尾步向 `database` / `auditstore` 写入最终状态；
  2. 宿主触发停机，若未在 `Unit.Quiesce` 中等待已准入请求排空，或未通过显式拓扑边声明消费依赖，底层连接池先执行 `Close`；
  3. 在途消费方的收尾写入因连接已关而静默丢失数据或报错。
- **标准验证夹具**：参照 [defensive_lifecycle_test.go](../../../../backend/tests/arch/defensive_lifecycle_test.go) 中的 `TestCleanupDependencySurvivesConsumerFinalDrain`，用双 channel 屏障把消费方精准卡在最后一次依赖写入前，触发 `Stop`，断言底层资源保持可用且 `Stop` 阻塞至消费方放行后才完成释放。
