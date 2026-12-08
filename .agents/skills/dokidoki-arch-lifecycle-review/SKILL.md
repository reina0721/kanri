---
name: dokidoki-arch-lifecycle-review
description: Use when reviewing pull requests, auditing Go microkernel units or extension leaves, or self-reviewing changes in dokidoki for ownership boundaries, quiescent shutdown ordering, concurrency safety, structured error codes, and negative-control test strength.
---

# DokiDoki 微内核生命周期与架构防御审查工作流

对标 `deepseek-harness` 的 `dsh-code-review`、`cordis-styling-nitpicking` 与 `dsh-error-handling`。审查前先运行 `./tools/go --fast run ./tools/testgate -tier=auto -plan-only -git-base <verified-base-ref>` 明确变更波及面，先读所属模块契约再审阅 diff，绝不凭印象审查。

## 1. 微内核与扩展生命周期三大 P0 阻塞项

逐条追踪从 `extension.go` 注册入口、`kernel/host` 的 `Init`/`Start`/`Quiesce` 到 `ResourceScope.Defer` 与 `TaskScope.Go` 的完整调用链（判定细则与反例见 [lifecycle-p0-rules.md](references/lifecycle-p0-rules.md)）：

1. **P0-1 隐式全局状态与越界单例**：
   - 拒绝任何包级可变 `map`/切片/缓存、全局 `current/active` 单例、`init()` 自注册或 `context.WithValue` 偷传服务。所有可变状态必须挂在显式生命周期 owner 实例上。
2. **P0-2 未达完全停稳（Unreversed Side Effect / Incomplete Teardown）**：
   - 调用 `cancel()`、`Close()` 或发终止信号仅是请求停止，绝不等于已停稳；任何启动了 goroutine、定时器、文件监听或子进程的组件，清理路径必须显式等待其退出，且单步清理失败不得跳过后续释放。
3. **P0-3 停机排空期底层依赖提前失活（Cleanup Dependency Survival）**：
   - 若在途请求或后台 worker 在收尾阶段仍需写数据库、刷持久审计（`auditstore`）或发事件，停机顺序必须严格满足：**`Quiesce` 停止新准入 -> 在途任务完成最后一次依赖调用并退出 -> `Defer` 关闭底层连接池**。

## 2. 结构化错误、正交上报与严禁吞错

- **领域机器码与原因链**：预期业务失败返回所属叶定义的稳定语义码（`<leaf>.<code>`），底层驱动/系统错误在适配边界转换并保留 `%w` 原因链；**严禁通过 `strings.Contains(err.Error(), ...)` 分支处理业务逻辑**。
- **取消语义独立**：`context.Canceled` 与 `context.DeadlineExceeded` 必须独立透传，禁止包装成普通“内部服务错误”或误判为空结果成功返回。
- **空白错误丢弃守卫**：任何 `_ = fn()` 丢弃可失败操作返回值的写法（由 [defensive_lifecycle_test.go](../../../backend/tests/arch/defensive_lifecycle_test.go) 门禁强制检查），仅允许单语句作用域并附带说明“为何丢弃该特定失败仍保持不变量合法”的同行注释。

## 3. 模块职责、窄端口与测试强度核查

- **零反向与零冗余扩面**：核对 `extension.json` 新增的每一条 `requires` 边是否必要、是否存在循环趋势；若某公开端口仅被单一内部实现调用，打回并下沉为私有闭包或内部包。
- **验证外部状态与负向对照**：测试断言必须检查真实 HTTP 响应、持久化状态、事件或资源释放结果，而非复述内部实现；凡新增静态守卫或回归用例，要求提供在违规/未修复输入上变红的负向对照证据。

## 4. 输出评审结论规范

按「阻塞缺陷（Blocker）→ 架构风险 → 可选改进」分级列出，每条指明精确 `文件:行号`、触发交错序列（Interleaving）、可观测危害与最小修复方案；已被绿色门禁自动拦截的格式细节不再重复罗列。
