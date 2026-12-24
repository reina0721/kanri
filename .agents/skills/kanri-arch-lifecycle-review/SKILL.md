---
name: kanri-arch-lifecycle-review
description: >-
  Use when reviewing pull requests, auditing Go microkernel units or extension leaves,
  or self-reviewing changes in Kanri for ownership boundaries, quiescent shutdown
  ordering, concurrency safety, structured error codes, and negative-control test strength.
---

# Kanri 微内核生命周期与架构防御审查工作流

审查前先在 `backend/` 下运行 `./tools/go --fast run ./tools/testgate -tier=auto -plan-only -git-base <verified-base-ref>` 理清变更波及面，阅读所属模块契约后再审阅 diff，依靠真实调用链而非模糊印象判断风险。

## 1. 微内核与扩展生命周期三项核心审查点

逐条追踪从 `extension.go` 注册入口、`kernel/host` 的 `Init`/`Start`/`Quiesce` 到 `ResourceScope.Defer` 与 `TaskScope.Go` 的完整调用链（判定细则见 [lifecycle-p0-rules.md](references/lifecycle-p0-rules.md)）：

1. **P0-1 避免隐式全局状态与越界单例**：
   - 不引入包级可变 `map`/切片/缓存、全局 `current/active` 单例、`init()` 自注册或 `context.WithValue` 暗传服务；所有可变运行状态挂在显式生命周期宿主实例上，确保多实例测试隔离与确定性销毁。
2. **P0-2 停机等待完全停稳（Quiescence）**：
   - 调用 `cancel()`、`Close()` 或发送终止信号仅是发出停止请求，不等于后台已停稳；凡启动了 goroutine、定时器、文件监听（如 `desktop-win` watcher）或子进程的组件，清理路径显式等待其彻底退出，且单步清理出错不跳过后续资源释放。
3. **P0-3 停机排空期保护底层依赖存活（Cleanup Dependency Survival）**：
   - 当在途请求或后台 worker 在收尾阶段仍需写 `datastore`、刷持久哈希链审计（`auditstore`）或写领域事件发件箱时，停机顺序保持：**`Quiesce` 停止新请求准入 → 在途消费方完成最后一次底层调用并退出 → `Defer` 逆序关闭底层连接池**。

## 2. 结构化错误、取消透传与空白丢弃原因

- **领域机器码与原因链**：预期业务失败返回所属叶定义的稳定语义码（`<leaf>.<code>`），底层驱动与操作系统错误在适配边界转换并保留 `%w` 原因链，不依赖 `strings.Contains(err.Error(), ...)` 分支判断业务逻辑。
- **取消语义独立**：`context.Canceled` 与 `context.DeadlineExceeded` 独立透传，不误包装成普通内部错误或当作空结果成功返回。
- **空白错误丢弃核验**：`_ = fn()` 丢弃可失败操作返回值时（受 [defensive_lifecycle_test.go](../../../backend/tests/arch/defensive_lifecycle_test.go) 检查），保持单语句作用域并附同行注释说明为何忽略该失败仍不破坏系统不变量。

## 3. 模块职责、窄端口与测试强度核查

- **单向依赖与精简导出面**：核对 `extension.json` 新增的每条 `requires` 边是否必要、是否构成环路趋势；仅被单一内部实现使用的公开接口应收敛回私有闭包或 `internal/` 子包。
- **外部可观测断言与负向对照**：测试断言核验真实 HTTP 响应、持久化数据、领域事件或资源释放结果，不复述内部私有控制流；新增架构守卫或回归测试需确认在违规/未修复输入上稳定变红。

## 4. 评审结论输出结构

按「阻塞缺陷（Blocker）→ 架构风险 → 可选改进」分级呈现，每条指明精确 `文件:行号`、触发交错序列（Interleaving）、可观测影响与最小修复路径；已被自动化门禁覆盖的格式细节不再重复罗列。
