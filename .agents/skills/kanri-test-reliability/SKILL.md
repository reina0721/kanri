---
name: kanri-test-reliability
description: >-
  Use when writing, reviewing, or debugging concurrent, network, datastore, subprocess,
  Windows filesystem, or timing-sensitive tests in Kanri, or when diagnosing flaky CI failures.
---

# Kanri 测试抗抖动（Anti-Flake）与并发可靠性工作流

编写在多进程、多 Worktree 与共享宿主机负载下均确定性通过的测试。概率性失败排查步骤见 [flake-diagnosis.md](references/flake-diagnosis.md)。

## 1. 默认四层并发重叠模型

设计测试夹具时，默认以下四层同时并发运行：
1. 同一测试包内的并行 `t.Parallel()` 用例；
2. `go test` 同时启动的多个包测试二进制；
3. 同一台机器上其他 Agent Worktree 正在运行的测试或本地开发容器；
4. 共享外部测试数据库实例（PostgreSQL / MongoDB 适配器测试）上的并发测试会话。

## 2. 原子资源分配与跨平台文件句柄约束

- **网络监听端口**：统一使用 `net.Listen("tcp", "127.0.0.1:0")` 原子获取内核分配端口并在监听成功后读取 `ln.Addr()`，避免“先探测空闲端口关闭后再二次绑定”引发跨进程抢占竞态。
- **临时目录与存储命名空间**：统一使用 `t.TempDir()` 与每用例唯一随机库名/集合前缀，不写入固定共享路径。
- **Windows 文件句柄异步释放**：在 `desktop-win/` 或跨平台文件测试中，Windows 子进程退出或文件关闭后内核句柄释放存在短暂延迟；重命名或清理锁/工作区文件遇到共享冲突（errno `5`/`32`/`33`）时采用有界短重试（参考 [devgo/main.go](../../../backend/tools/devgo/main.go)），同时原样透传其他真实 I/O 错误。
- **环境变量隔离**：优先通过显式配置结构体注入；确需使用 `t.Setenv` 时不与 `t.Parallel()` 混用。

## 3. 同步在显式状态屏障上，不靠掩盖式延迟

以下方式会掩盖真实并发竞态而非修复问题，不作为测试修复手段：
- 插入 `time.Sleep` 猜测后台协程启动、事件投递或文件监听回调时机；
- 未查明阻塞条件就盲目成倍放大超时阈值；
- 给确定性本地测试套无条件重试循环；
- 因单个夹具缺少隔离而将整套测试退化为全局串行；
- 删减或弱化核心状态一致性断言。

**稳健做法**：使用显式就绪信号、`chan struct{}` 屏障或可注入假时钟（`system/primitives` 时钟接口）精确控制并发交错次序；`time.After` / `context.WithTimeout` 仅作防死锁兜底上限，且测试外层超时远大于被测内部短超时（例如验证 `20ms` 超时机制时外层给 `5s`），避免高负载下外层计时器抢跑。

## 4. 停稳回收覆盖失败路径

获取资源后紧接注册 `t.Cleanup(...)` 停稳回收函数，确保用例中途触发 `t.Fatal` 时仍能停止子进程、关闭监听器并等待后台协程彻底退出。
