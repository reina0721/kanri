---
name: dokidoki-test-reliability
description: Use when writing, reviewing, or debugging concurrent, network, MongoDB replica-set, subprocess, filesystem, or timing-sensitive tests in dokidoki, or when diagnosing flaky CI failures.
---

# DokiDoki 测试抗抖动（Anti-Flake）与并发可靠性工作流

构建在多进程、多 Worktree 与共享宿主机负载下依然 100% 确定通过的测试。概率性失败诊断步骤见 [flake-diagnosis.md](references/flake-diagnosis.md)。

## 1. 默认四层并发重叠模型

编写任何测试夹具时，默认以下四层同时并发运行：
1. 同一测试包内的并行 `t.Parallel()` 用例；
2. `go test` 同时启动的多个包测试二进制；
3. 同一台机器上其他 Agent Worktree 正在运行的测试或本地服务；
4. 共享 MongoDB 副本集实例上的并发测试会话。

## 2. 原子资源分配与跨平台文件约束

- **网络监听端口**：一律使用 `net.Listen("tcp", "127.0.0.1:0")` 原子获取内核分配端口，并在监听成功后读取 `ln.Addr()`；**严禁“先探测空闲端口关闭后再二次绑定”**。
- **临时目录与数据库命名空间**：一律使用 `t.TempDir()`（自动清理）与每用例唯一随机数据库名，禁止写入可预测固定路径。
- **Windows 句柄异步释放**：Windows 下子进程退出或文件关闭后句柄释放存在短暂内核延迟；重命名或清理锁/工作区文件遇到共享冲突（errno `5`/`32`/`33`）时采用有界短重试（参考 [workspace/main.go](../../../backend/tools/workspace/main.go)），严禁吞掉其他真实 I/O 错误。
- **环境变量与全局状态隔离**：优先构造显式配置注入；确需使用 `t.Setenv` 时不得与 `t.Parallel()` 混用。

## 3. 同步在显式状态上，严禁掩盖式修法

以下做法属于**掩盖缺陷（Flake-Masking）**，一律禁止作为修复手段提交：
- 靠插入 `time.Sleep` 等待异步协程启动、消息投递或资源释放；
- 未查明等待条件就盲目成倍调大超时阈值；
- 给本地确定性测试套无脑重试循环；
- 因单个夹具未隔离就把整个测试套件退化为全局串行；
- 删除或弱化核心状态断言。

**正确做法**：使用显式就绪事件、`chan struct{}` 屏障、可控假时钟（`system/primitives` 时钟端口）来精确控制并发交错顺序；`time.After` / `context.WithTimeout` 仅作为防死锁兜底上限，且测试外层超时必须远大于被测内部超时（如测 `20ms` 超时，外层给 `5s`），防止机器负载高时外层先抢跑。

## 4. 清理达到停稳且覆盖断言失败路径

资源获取后立即紧接 `t.Cleanup(...)` 注册回收函数，确保中间 `t.Fatal` 时仍能停止子进程、关闭监听器并等待后台协程完全退出。
