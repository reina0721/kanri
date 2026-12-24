---
name: kanri-leaf-extension
description: >-
  Use when adding or modifying an autonomous domain or integration extension leaf under
  backend/extensions/domains/ or backend/extensions/integrations/ in Kanri, especially
  when developing an extension concurrently while another task refactors core architecture.
---

# Kanri 自治扩展叶开发工作流

所有业务能力与外部集成均封闭在所属叶目录 `backend/extensions/domains/<group>/<leaf>/` 或 `backend/extensions/integrations/<leaf>/` 内完成（扩展机制说明见 [extensions/README.md](../../../backend/extensions/README.md)）。

## 1. 隔离启动与契约解耦

1. 按 [kanri-task-triage](../kanri-task-triage/SKILL.md) 评估并发写域：单会话无并发 `in_progress` 冲突时直接在当前活跃工作区推进；存在跨会话并发写域/契约冲突或需构建堆叠分支时，创建独立 Worktree 并将 `writeScopes` 限定在所属叶目录。
2. 若另一任务正在重构本扩展需要消费的能力契约，基于其已发布的 `stack-0-seam` 检查点分支创建本工作树（`-from <seam-branch> -depends <seam-task-id>`）。
3. **用消费叶本地窄接口解耦上游进度**：扩展叶之间不直接 `import` 彼此包（含测试）；在本叶内部定义所需的最小 Go `interface`（结合匿名结构体转换对齐跨叶传输结构），用内存替身即可在叶内跑通全部业务单测。

## 2. 单叶开发五步结构

1. **领域用例层（`internal/<domain>/`）**：
   - 首参透传标准 `context.Context`，显式接收主体标识与业务输入结构体；
   - 返回领域结果或带稳定语义码（`<leaf>.<code>`）的领域错误，不引入 `net/http`、不硬编码用户可见文案、不通过 `context.WithValue` 隐式传递业务服务。
2. **去中心化多语言词条（`internal/locales/`）**：
   - 在 `en.json`、`zh-Hans.json`、`zh-Hant.json`、`ja.json`、`ko.json` 五语种文件中同步维护 `<leaf>.*` 键，保持占位符 `{param}` 完全一致，并通过 `expression.LazyCatalog` 导出。
3. **传输适配层（`internal/http/` 或 `internal/httpapi/`）**：
   - 通过 `platform/webpolicy` 统一解码与写出标准响应信封，为写接口与管理接口绑定静态权限码 `Route.Permission`。
4. **持久化与准备项（`internal/store/`）**：
   - 按需消费引擎无关 datastore 端口（持久化结构体统一使用 `ds:"..."` 标签，零具体数据库/中间件驱动导入），仅访问本叶自有集合/表，并在 `storage.descriptors@1` 声明幂等建表与建索引钩子；
   - 跨扩展叶不共享底层非共置数据库事务（共置伙伴域仅按 `TxPartners` 通过 `WithinCoLocatedTx` 受控协作，分库时走有序提交与补偿回滚）；跨叶异步联动优先通过单叶本地事务 + 持久领域事件发件箱（`domainevents.dispatcher@1`）实现，动态配置通过 `runtimecfg` 规格声明。
5. **薄入口、实心契约与就近调用说明书（`extension.go` + `extension.json` + `openapi.yaml` + `README.md`）**：
   - `extension.go` 仅负责声明、构造器委派与贡献提交，在注册期不做 I/O、不读环境变量、不起后台协程；
   - 凡贡献 `transport.http.routes` 或 `transport.stream.routes` 的扩展叶，按 [api-contract-and-usage-design](../api-contract-and-usage-design/SKILL.md) 与 [双资产骨架](references/http-leaf-readme-skeleton.md) 同步维护实心 `openapi.yaml`（完整请求/响应 DTO 字段，且 `security` 仅引用 [openapi-base.yaml](../../../backend/contracts/transport/openapi-base.yaml) 已注册方案）及同目录颗粒化 `README.md`（含路由鉴权总表、分能力调用编排与源自真实拒绝分支的错误示范），由 `arch-static` 与 `doccheck` 自动守护。

## 3. 避开全局争用热点的两阶段生成规程

- **日常编码阶段（叶内自治闭环）**：
  - 编码中途不必频繁提交 `extensions/catalog/*/profile.json`、`catalog_gen.go` 或聚合 OpenAPI 文件，以免与其他并行分支在全局汇聚文件上提早冲突；
  - 直接使用秒级单叶快反验证：
    ```sh
    ./tools/go --fast test -count=1 ./extensions/domains/<group>/<leaf>/...
    make arch-static
    ```
- **合流收口阶段（单点接入选集）**：
  - 变基至最新目标基线后，将新增单元加入对应 `extensions/catalog/<profile>/profile.json`，一次性执行绑定生成与核验：
    ```sh
    ./tools/go run ./tools/extcatalog generate -profile serverfull
    ./tools/go run ./tools/extcatalog check -profile serverfull
    ./tools/go run ./tools/extcatalog openapi -root . -profile serverfull -out extensions/catalog/serverfull/openapi.generated.json
    ```
  - 若触碰公开 HTTP 契约，在 `web/` 与 `console/` 同步刷新派生类型，随后按 [kanri-scoped-gates](../kanri-scoped-gates/SKILL.md) 运行 `make gate-auto` 与 `make surface-check`。
