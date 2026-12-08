---
name: dokidoki-leaf-extension
description: Use when adding or modifying a domain or integration extension leaf under backend/extensions/domains/ or backend/extensions/integrations/ in dokidoki, especially when developing an extension concurrently while another task refactors core architecture.
---

# DokiDoki 自治扩展叶开发工作流

所有业务能力与外部集成均封闭在所属叶目录 `backend/extensions/domains/<group>/<leaf>/` 或 `backend/extensions/integrations/<leaf>/` 内完成（扩展规范见 [extensions/README.md](../../../backend/extensions/README.md)）。

## 1. 隔离启动与契约对齐

1. 按 [dokidoki-task-triage](../dokidoki-task-triage/SKILL.md) 创建独立 Worktree，将 `writeScopes` 精确限定在 `backend/extensions/domains/<group>/<leaf>`。
2. 若另一任务正在重构本扩展需要消费的能力契约，基于其已发布的 `stack-0-seam` 检查点分支创建本工作树（`-from <seam-branch> -depends <seam-task-id>`）。
3. **用本地窄接口解耦上游实现进度**：消费叶绝不直接 `import` 其他叶的包；在本叶内部定义所需的最小 Go `interface`，用内存替身即可在叶内把全部业务单测跑通，无需等待上游提供者的底层实现完工。

## 2. 单叶开发标准五步

1. **领域用例层（`internal/<domain>/`）**：
   - 首参透传标准 `context.Context`，显式接收主体标识与业务输入结构体；
   - 返回领域结果或带稳定语义码的领域错误，**禁止引入 `net/http`、禁止硬编码用户可见文案、禁止用 `context.WithValue` 传业务依赖**。
2. **去中心化多语言词条（`internal/locales/`）**：
   - 在 `en.json`、`zh-Hans.json` 等语种文件中同步维护 `<leaf>.*` 键，保持占位符 `{param}` 完全一致，并通过 `expression.LazyCatalog` 导出。
3. **传输适配层（`internal/http/` 或 `internal/httpapi/`）**：
   - 通过 `platform/webpolicy` 统一解码与写出标准响应信封，为写接口绑定静态权限码 `Route.Permission`。
4. **持久化与准备项（`internal/store/`）**：
   - 仅访问本叶拥有的集合；跨集合需求走提供者公开窄端口；事务回调内统一使用驱动派生的 `ctx`。
5. **薄入口与契约声明（`extension.go` + `extension.json` + `openapi.yaml`）**：
   - `extension.go` 只做声明、构造器委派与贡献提交，**禁止在注册期做任何 I/O、读环境变量或起协程**；
   - 路由贡献与本叶 `openapi.yaml` 保持 1:1 严格对齐。

## 3. 避开全局争用热点的两阶段生成纪律

- **日常编码阶段（叶内自治闭环）**：
  - 不必反复提交 `extensions/catalog/*/profile.json`、`catalog_gen.go` 或全局路由底账的变更，避免与其他并行分支在全局汇聚文件上提早冲突；
  - 直接使用秒级单叶快反验证：
    ```sh
    ./tools/go --fast test -count=1 ./extensions/domains/<group>/<leaf>/...
    make arch-static
    ```
- **合流收口阶段（单点接入选集）**：
  - 在变基到最新目标基线后，将新增单元加入对应 `extensions/catalog/<profile>/profile.json`，一次性执行绑定生成与核验：
    ```sh
    ./tools/go run ./tools/extcatalog generate -profile serverfull
    ./tools/go run ./tools/extcatalog check -profile serverfull
    ./tools/go run ./tools/extcatalog openapi -profile serverfull
    ```
  - 随后按 [dokidoki-scoped-gates](../dokidoki-scoped-gates/SKILL.md) 跑 `gate-auto` 与 `surface-check`。
