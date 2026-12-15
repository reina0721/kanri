---
name: kanri-review-and-reliability
description: >-
  Use in Kanri when reviewing pull requests, auditing Go microkernel units or extension
  leaves for lifecycle shutdown ordering, ownership boundaries, and blank error discards,
  or when writing and debugging concurrent, network, datastore, subprocess, Windows
  filesystem, or timing-sensitive anti-flake tests.
---

# Kanri 微内核生命周期审查与并发测试抗抖动工作流

合并 PR 架构防御审查与抗抖动（Anti-Flake）测试规范。细分 P0 判定与反例见 [lifecycle-p0-rules.md](references/lifecycle-p0-rules.md)，偶发失败排查见 [flake-diagnosis.md](references/flake-diagnosis.md)。

## 一、微内核生命周期与错误契约审查

审查前先运行 `./tools/go --fast run ./tools/testgate -tier=auto -plan-only -git-base <verified-base-ref>` 明确波及面，先读模块契约再审 diff：

1. **三大 P0 阻塞项**（追踪 `extension.go` → `kernel/host` `Init`/`Start`/`Quiesce` → `ResourceScope.Defer` / `TaskScope.Go`）：
   - **P0-1 隐式全局状态**：拒绝包级可变缓存/单例、`init()` 自注册或 `context.WithValue` 偷传服务；
   - **P0-2 未达完全停稳**：`cancel()`/`Close()` 仅是发出停止请求，清理路径必须等待所有协程、定时器、文件监听与子进程彻底退出，且单步清理失败不跳过后续释放；
   - **P0-3 停机排空期底层提前失活**：确保 `Quiesce` 停新准入 → 在途消费方完成最后一次 `datastore`/`auditstore` 写入并退出 → `Defer` 关闭底层连接池。
2. **结构化错误与空白丢弃守卫**：
   - 预期业务失败返回 `<leaf>.<code>` 稳定语义码，适配边界转换底层错误并保留 `%w`，透传 `context.Canceled`/`DeadlineExceeded`；
   - 任何 `_ = fn()` 丢弃可失败返回值（由 [defensive_lifecycle_test.go](../../../backend/tests/arch/defensive_lifecycle_test.go) 门禁守护），仅允许单语句作用域并附同行注释说明为何丢弃该失败不破坏不变量。
3. **模块边界与评审输出**：核对 `extension.json` 每条新增 `requires` 是否必要、单一内部实现的公开端口应下沉；结论按「阻塞缺陷 → 架构风险 → 可选改进」列精确 `文件:行号`、触发交错序列、危害与最小修复，不重复罗列绿灯格式细节。

## 二、四层并发重叠与抗抖动（Anti-Flake）测试规范

编写任何测试默认同时存在四层并发：① 包内 `t.Parallel()`；② `go test` 多包并发进程；③ 同机其他 Worktree 测试；④ 共享外部测试实例（MongoDB / PostgreSQL）。

1. **原子资源分配与跨平台约束**：
   - **监听端口**：一律 `net.Listen("tcp", "127.0.0.1:0")` 原子分配后读 `ln.Addr()`，严禁“先探空闲端口关闭再二次绑定”；
   - **临时目录与库名**：一律 `t.TempDir()` 与每用例唯一随机库名/命名空间；
   - **Windows 句柄异步释放**：重命名或删除刚关闭文件/锁遇共享冲突（errno `5`/`32`/`33`）采用有界短重试（参考 [devgo/main.go](../../../backend/tools/devgo/main.go)），严禁吞掉其他真实 I/O 错误；
   - **环境变量隔离**：优先显式配置注入，使用 `t.Setenv` 时不得混用 `t.Parallel()`。
2. **显式状态同步，严禁 Flake-Masking**：
   - 禁止用 `time.Sleep` 猜协程时机、盲目放大超时、给确定性测试套无脑重试循环、把全套测试退化为全局串行或弱化断言；
   - 统一使用就绪事件、`chan struct{}` 屏障或可控假时钟控制并发交错；`context.WithTimeout` 仅作防死锁兜底且外层预算远大于被测内部超时（如测 `20ms` 超时外层给 `5s`）。
3. **停稳回收覆盖失败路径**：资源获取后立即紧接 `t.Cleanup(...)` 注册停稳回收，确保中途 `t.Fatal` 时仍停止子进程、关监听并等协程退出。
