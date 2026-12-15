---
name: kanri-backend-architecture
description: >-
  Use in Kanri when refactoring backend microkernel layers (kernel, contracts, assemble,
  system, platform, provider APIs), splitting/moving packages, or adding and modifying
  autonomous extension leaves under backend/extensions/domains/ or backend/extensions/integrations/.
---

# Kanri 后端微内核重构与自治扩展叶开发工作流

覆盖底层架构重构与业务/集成扩展叶全流程（扩展机制概览见 [extensions/README.md](../../../backend/extensions/README.md)）。

## 一、底层架构重构与拆包纪律

1. **先分流「内部重构」与「契约演进」**：
   - **纯内部重构（公开签名零变化）**：在 `taskcoord` 登记 `-frozen backend/contracts`（或本叶 `api/`、`extension.json`），允许与扩展任务完全并行；
   - **契约演进（改协议或能力边界）**：先在 `stack-0-seam` 提交新接口、能力版本与最小桩代码，过三模块 `make vet` 后标记 `checkpoint`，让下游扩展叶立即基于该分支并行开发。
2. **守卫先行与负向对照**：新增架构约束时，先在 `backend/tests/arch/` 编写静态守卫并在违规样本上运行 `make arch-static` 亲眼见红，再修复变绿；历史存量分批清退用 `testdata/*_baseline.json` 锁死只减不增上限。
3. **纯物理搬迁分刀边界**：以等价重构为目标的拆包/移目录提交，须保持 HTTP 状态码、错误码、Cookie、`ds:` 持久化字段与副作用全等，顺带发现的独立 bug 另开提交修复；但在面向架构正道重塑腐化实现时，不得拿本条保留存量缺陷或双轨妥协。
4. **多任务重构三条约束**：垂直异域各自冻结契约并行；同链上下游严沿 `kernel <- contracts <- assemble <- system/platform <- domains` 堆叠（见 [kanri-workspace-coordination](../kanri-workspace-coordination/SKILL.md)）；全仓横切多叶同一时间仅允许一个写分支走单主控扇出。

## 二、自治扩展叶五步开发

所有业务与外部集成封闭在 `backend/extensions/domains/<group>/<leaf>/` 或 `backend/extensions/integrations/<leaf>/` 内完成：

1. **领域用例层（`internal/<domain>/`）**：
   - 首参透传 `context.Context`，显式接收主体与输入结构；跨叶协作在本叶内定义最小本地 Go 接口（用内存替身即可叶内自测），严禁跨叶 `import`；
   - 返回领域结果或 `<leaf>.<code>` 稳定语义错误码，禁止引入 `net/http` 或硬编码用户可见文案。
2. **去中心化多语言词条（`internal/locales/`）**：
   - 同步维护各语种 `<leaf>.*` 词条与一致的 `{param}` 占位符，经 `expression.LazyCatalog` 导出。
3. **传输适配层（`internal/httpapi/`）**：
   - 通过 `platform/webpolicy` 统一解码与写出标准信封，写接口与管理接口绑定静态权限码 `Route.Permission`。
4. **持久化与准备项（`internal/store/`）**：
   - 消费引擎无关 datastore 端口（持久化结构体统一使用 `ds:"..."` 标签，零具体数据库驱动导入），仅访问本叶自有集合/表，并在 `storage.descriptors` 声明幂等索引准备项；
   - 严禁跨扩展叶共享底层数据库事务，跨叶一致性走单叶本地事务 + 发件箱或幂等补偿；动态配置通过 `runtimecfg` 字段规格声明。
5. **薄入口与实心契约（`extension.go` + `extension.json` + `openapi.yaml`）**：
   - `extension.go` 仅做声明、构造委派与贡献提交，注册期零 I/O、零读环境、零起协程；
   - 路由贡献与本叶 `openapi.yaml` 1:1 对齐，遵循 [api-contract-and-usage-design](../api-contract-and-usage-design/SKILL.md) 声明完整请求/响应 DTO 字段，且 `security` 仅引用 [openapi-base.yaml](../../../backend/contracts/transport/openapi-base.yaml) 已注册方案。

## 三、避开争用热点的两阶段生成纪律

- **叶内编码阶段**：不频繁改动全局 `extensions/catalog/*/profile.json` 与 `catalog_gen.go`，直接跑秒级叶内快反：
  ```sh
  ./tools/go --fast test -count=1 ./extensions/domains/<group>/<leaf>/...
  make arch-static
  ```
- **合流收口阶段**：变基至最新基线后将新单元加入目标 `profile.json`，一次性生成并校验，再按 [context-ripple-and-sync](../context-ripple-and-sync/SKILL.md) 与 [kanri-gates-and-tooling](../kanri-gates-and-tooling/SKILL.md) 收尾：
  ```sh
  ./tools/go run ./tools/extcatalog generate -profile serverfull
  ./tools/go run ./tools/extcatalog check -profile serverfull
  ./tools/go run ./tools/extcatalog openapi -root . -profile serverfull -out extensions/catalog/serverfull/openapi.generated.json
  ```
  触碰 `BaseL3` 共享底座合流前补齐三模块 `make vet` 与完整 `make verify`。
