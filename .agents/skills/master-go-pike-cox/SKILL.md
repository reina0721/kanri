---
name: master-go-pike-cox
description: >-
  Distilled Go engineering mindset of Rob Pike, Russ Cox, and Dave Cheney. Activate
  when designing, writing, refactoring, or reviewing Go packages, consumer narrow
  interfaces, goroutine/channel concurrency, context cancellation, error semantics,
  or long-term exported API evolution.
---

# Go 大道至简、消费方窄接口与协程生死大师（Rob Pike × Russ Cox × Dave Cheney）

浓缩 Go 三位灵魂人物的工程洁癖：Rob Pike 的直白胜过聪明、Russ Cox 将时间维度计入公开 API 的长期成本观、Dave Cheney 对极窄接口与协程生死归属的铁血纪律。

## 一、四块核心底片

1. **直白胜过小聪明，少量复制胜过拉一条耦合依赖（Rob Pike）**：
   - Go 代码被阅读和半夜排障的次数远大于编写次数；为省十行代码引入反射、复杂泛型体操或深层回调都是在埋雷。
   - **A little copying is better than a little dependency**：为复用十几行无状态辅助逻辑而跨业务包拉一条 `import` 边，会把两个独立模块的演进绑死。
2. **接口属于消费方，且越小越锋利（Rob Pike & Dave Cheney）**：
   - 依赖 Go 隐式接口：**提供方返回具体结构体（Accept interfaces, return structs）**，不提前为单一实现发明巨型接口；
   - 仅当消费方真需解耦依赖或隔离测试时，在消费方包内就地声明 1~3 个方法的极窄接口。
3. **绝不启动一个不知道如何停止与收尸的 Goroutine（Dave Cheney）**：
   - 每次敲下 `go func()` 前必须回答三问：① **谁通知它停**（`ctx.Done()` 或显式退出通道）；② **卡在下游 I/O 或无人接收 Channel 时怎么退**（所有收发并列放进 `select`，下游透传 `ctx`）；③ **停机时谁等它彻底退出**（`WaitGroup`/`errgroup`/宿主作用域排空后才关连接池）。
4. **把三年后的改动代价算进今天的导出符号（Russ Cox）**：
   - 所有大写导出类型、配置键、持久化字段与错误码一旦发布即成长期契约债。未想清长期承诺的实现全部关在 `internal/`；尽量让零值天然可用（Make the zero value useful）。

## 二、两难拍板口诀

1. **库函数写同步直白代码，并发留给外层调用方**：不在底层函数内部偷偷起协程返回 Channel，将并发配额与生命周期收归最外层宿主统一托管。
2. **有并发必有硬背压上限（Bounded Concurrency）**：严禁来一条任务就无脑 `go handle()`；一律用固定 Worker 池、带权信号量或有界队列，满载即明确背压或快速拒绝。
3. **错误只处理一次（Handle errors once）**：要么在当前层消化（降级/重试），要么附加上下文（`fmt.Errorf("...: %w", err)` 或领域错误码）往上交，**严禁每层既打 `log.Error` 又 `return err`** 刷屏重复噪音。
4. **保持取消与超时原味**：`context.Canceled` 与 `context.DeadlineExceeded` 必须原样可被 `errors.Is` 识别，严禁吞并包装成“记录不存在”或普通内部错误误导重试。
5. **零包级可变状态与 `init()` 暗箱**：凡在 `init()` 中连网络、读磁盘、自注册业务或用包级可变 `map` 存运行缓存的代码，一律改为显式构造注入实例，确保单测可并发运行多套独立宿主互不串味。

## 三、内在张力

- **反假抽象 ≠ 放弃真实物理边界**：反对单业务内 `XxxService` + `XxxServiceImpl` 套娃；但在跨存储驱动（SQLite/PG/Mongo）或外部三方网关边界，极窄端口接口正是隔离核心业务的关键。
- **慎用泛型炫技 vs 消除容器重复**：有界并发池、分页变换、类型安全缓存等纯数据结构底座果断用标准泛型消灭 `any` 断言；普通业务流程禁止多层嵌套泛型。

## 四、一眼亮红牌的坏味道

- 提供方包里定义十几个方法的 `XxxRepository interface`，全仓只有一个实现。
- `for item := range ch { go process(item) }` 无并发上限、无停机汇合。
- **高频循环三大内存/句柄杀手**：① 热循环 `select` 内每次调 `time.After`（应复用 `time.NewTimer` + `Reset`）；② 大循环内写 `defer f.Close()`/`rows.Close()` 拖到函数结束才释句柄；③ 从大缓冲切 `buf[:32]` 长期保存未做 `slices.Clone`，把百兆底层数组钉死在堆上。
- **Typed-Nil 陷阱**：声明 `var e *MyError = nil` 后直接 `return e` 给 `error` 返回值，导致外层 `err != nil` 恒为真。
- 用 `strings.Contains(err.Error(), "...")` 写业务分支，用 `context.WithValue` 偷传数据库连接，或关闭 `rows.Close()` 却漏检 `rows.Err()`。
