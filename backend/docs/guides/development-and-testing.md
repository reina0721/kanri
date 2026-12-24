# 开发与测试

Kanri 的后端、Web 知识工作区、管理控制台、CLI 与容器脚手架统一在 Linux 环境（原生 Linux、WSL、`.devcontainer/` 或 `dev-scaffold/`）内构建与验证；`desktop-win/` 的 Win32 / Wails v3 原生组件在 Windows 环境验证。

## 工作区预热与本地全栈联调

在 `dev-scaffold/` 下无需在宿主机安装 Go、Node.js 或 pnpm，即可通过 Compose Watch 拉起热重载开发栈：

```sh
cd dev-scaffold
cp .env.example .env
docker compose up --watch
```

若直接在 Linux / WSL 终端开发后端，先在 `backend/` 下生成工作树私有的 `.cache/go.work` 并校验全部静态发行选集：

```sh
cd backend
make prepare
make run
```

## 引擎无关扩展叶开发步骤

1. **领域与窄接口隔离**：在 `extensions/domains/<group>/<leaf>/internal/` 内声明消费方最小 Go 接口与 `<leaf>.<code>` 语义错误码，不直接导入兄弟扩展叶包。
2. **多语言与持久描述符**：同步维护 `internal/locales/{en,zh-Hans,zh-Hant,ja,ko}.json` 词条，持久化结构体使用 `ds:"..."` 标签并通过 `storage.descriptors@1` 注册幂等表与索引准备钩子。
3. **契约与说明书双资产**：维护实心 `openapi.yaml` 与同目录 `README.md`（包含 `接口与鉴权`、`能力详解与调用示例`、`错误示范与排障` 三节），收口时运行 `extcatalog` 刷新静态选集绑定与聚合 OpenAPI。

## 分层测试与门禁排查

| 层级 | 命令（在 `backend/` 下） | 校验范围 |
|---|---|---|
| **单叶快测** | `./tools/go --fast test -count=1 ./extensions/domains/<group>/<leaf>/...` | 跳过全选集重检，基于纯 Go SQLite 秒级运行单叶用例与存储单测 |
| **L1 静态架构守卫** | `make arch-static` / `make test-l1` | 四象限单向依赖、薄入口、跨叶隔离、多语言键对齐与 AST 命令存活校验 |
| **SPI 增量闭包门禁** | `make gate-auto` | 基于 `testgate` 依赖图自动识别受影响扩展叶、选集与传递消费方测试 |
| **表面锁与文档门禁** | `make surface-check` / `make doccheck` | 核验 HTTP 路由、配置键、`ds:` 字段兼容锁及全仓 Markdown 链接、锚点与预算 |
| **全量与竞态终验** | `make dev-db-up` → `make verify` / `make race` → `make dev-db-down` | 三模块 `go vet`、跨存储兼容测试、恢复演练与并发竞态验证 |
