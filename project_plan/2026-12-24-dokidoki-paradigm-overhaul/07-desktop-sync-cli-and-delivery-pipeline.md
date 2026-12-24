# 卷 07：`desktop-win/` 同步内核解耦、`cli/` 共源与交付流水线

[← 上一卷：`console/` 治理控制台重塑](06-console-governance-workbench-redesign.md) · [返回总纲](README.md) · [下一卷：分波次实施路线与验收门禁 →](08-phased-execution-waves-and-verification-gates.md)

除后端与两大 Web 工作区外，Kanri 还拥有独特的原生桌面双向同步守护进程（`desktop-win/`）、自动化命令行客户端（`cli/`）以及面向轻量私有化部署的容器与脚本编排体系（`deploy/`、`dev-scaffold/`、`.github/workflows/`）。本卷规划外围客户端与持续交付体系的结构解耦与加固方案。

## 一、`desktop-win/`（77 KB `engine.go`）跨平台同步内核与 Win32 宿主层解耦

### 1. 现状代码审计

`desktop-win/` 的功能完成度很高（双静态进程 `kanri-desktop.exe` + `kanri-syncd.exe`、SDDL 命名管道、Windows Credential Manager、NTFS FileIndex 移动检测、`cldapi.dll` Cloud Files 按需水合、Windows Hello 解锁与纯 Go `kanri-pack` 打包），但存在两处明显的架构耦合：
- `desktop-win/internal/engine/engine.go` 单文件膨胀至 **76,957 B**，将纯平台无关的双向同步状态机（基线拉取、增量游标对账、ACL 纪元重算、三阶段 `plan -> upload -> commit` 推送、4 种冲突策略裁决、离线队列恢复、一键批次 `rollback`）与 Windows 专属的 CFAPI 占位符水合/脱水、Windows Hello 二次验证缓存混写在同一个巨型包中；
- `desktop-win/internal/api/client.go`（28.7 KB）与 `cli/internal/client/client.go`（8.3 KB）各自手写了一套访问后端 `/api/v1/sync/*`、`/api/v1/storage/uploads*`、`/api/v1/spaces/*` 的 Go HTTP 客户端与 DTO 结构体，缺少针对后端 OpenAPI 契约的自动化保真校验。

### 2. 分形拆包与宿主窄端口（Host Port）隔离设计

保持 `CGO_ENABLED=0` 纯静态编译不变，将 `desktop-win/internal/engine/` 按状态机职责与平台边界拆解：

```mermaid
flowchart TB
    subgraph PureSyncCore["平台无关纯 Go 同步内核（可在 Linux CI 直接跑 -race 并发交错测试）"]
        Coord["engine/coordinator\n同步周期调度 · 暂停/恢复 · 停机有界排空"]
        Pull["engine/puller\n基线清单 · 增量游标 · ACL Epoch 变更收敛"]
        Push["engine/pusher\n本地变更聚合 · SHA-256 去重 · dry-run plan · 原子批次 commit"]
        Conflict["engine/conflict\n双端并发修改检测 · 冲突副本命名 · 可视化裁决恢复"]
        Wipe["engine/lifecycle\n批次一键回滚 · 远端擦除策略执行"]
    end

    subgraph HostPorts["窄宿主端口（Ports）"]
        CloudPlaceholderPort["CloudPlaceholderPort\n按需占位符注册 / 水合 / 脱水 / 状态徽章"]
        FileIdentityPort["FileIdentityPort\n底层文件唯一标识（移动/重命名检测）与原子替换"]
        BiometricPort["BiometricGatePort\n本地生物识别/PIN 解锁校验"]
        CredPort["CredentialStorePort\n按 Profile 隔离的系统安全凭据读写"]
    end

    PureSyncCore --> HostPorts
    WinAdapters["internal/winint + internal/credstore\nWindows CFAPI / NTFS FileIndex / Windows Hello / WinCred 实现"] -.->|"Windows 编译标签注入"| HostPorts
    MemAdapters["engine/enginetest\n纯内存确定性故障注入替身"] -.->|"Linux / Windows 单测注入"| HostPorts
```

- **核心工程收益**：
  1. 拆分后每个子包保持在 `10 KB ~ 18 KB` 的清爽体量，且**整个纯同步核心状态机可在 Linux 容器与 GitHub Actions Linux Runner 上直接开启 `go test -race` 高频并发压测**（模拟断网、乱序推送、服务端 409 冲突、半途取消停机排空），不再受限于必须启动 Windows 虚拟机才能验证核心同步算法；
  2. 为未来按需扩展 macOS（FileProvider + Keychain）或 Linux（桌面守护进程 + Secret Service）保留职责解耦的宿主接口（当前阶段遵循 `Panoramic Reserve` 零空壳原则，不预先创建空的 `desktop-mac/` 目录）；
  3. **桌面托盘前端（`desktop-win/frontend/`）体验对齐**：复用 `web/` 提炼的五语种 `:lang()` CJK 字族、首帧零闪白引导、`tabular-nums` 传输速率对齐与按压触觉令牌，让桌面悬浮窗与 Web 工作区拥有一致的品牌器物感。

## 二、Go 客户端（`desktop-win` & `cli`）与后端 OpenAPI 契约防漂移

- 在 `backend/tests/arch/`（或跨模块契约校验工具）中增加客户端契约一致性检查：解析 `backend` 导出的 OpenAPI 3.1 Schema，核验 `desktop-win/internal/api/` 与 `cli/internal/client/` 消费的端点路径、HTTP 方法及 JSON 字段名均存在于服务端当前公开契约中，杜绝后端字段演进后 CLI 或桌面端在运行期才静默解码出零值。

## 三、全路径独立 PR CI 门禁与无 Docker Desktop 的 WSL 原生联调优化

### 1. 补齐按路径精确触发的 GitHub Actions PR 门禁（`.github/workflows/`）

当前仓库仅有 `.github/workflows/backend.yml` 与发布期 `release.yml`，前端或桌面端 PR 缺少独立快速的自动化架构与契约门禁。对标 `project-dokidoki/.github/workflows/{backend,console,frontend}.yml` 补齐三套按路径过滤（`paths:`）的快速 PR 工作流：

| 工作流文件 | 触发路径 | 执行门禁步骤 |
|---|---|---|
| `backend.yml`（升级） | `backend/**`、`.agents/**`、`project_plan/**`、`README.md` | 零外库快速 `make test-l1`、`make doccheck`、`make surface-check`、零外库纯 SQLite `make verify` 与 `make race`；另设独立并行 Job 跑 PostgreSQL / MongoDB 8.0 适配器兼容矩阵 |
| `web.yml`（新增） | `web/**`、`backend/extensions/**/openapi.yaml` | `pnpm run sync:openapi:check`（零漂移）、`pnpm run site-config:check`、`pnpm run arch:check`、类型检查、Vitest 单元与 Playwright 双引擎关键流测试 |
| `console.yml`（新增） | `console/**`、`backend/extensions/**/openapi.yaml` | `pnpm run sync:openapi:check`、`pnpm run arch:check`、`pnpm run knip`、类型检查与 Headless Chromium 治理工作台交互测试 |
| `desktop-and-cli.yml`（新增） | `desktop-win/**`、`cli/**` | Linux Runner 跑 `cli` 测试、`desktop-win/frontend` 构建单测及解耦后的跨平台同步核心 `-race` 测试；Windows Runner 跑 `CGO_ENABLED=0 go test ./...` 与双 `.exe` 静态编译校验 |

### 2. Windows 宿主机编辑 + WSL 原生 Docker Engine 联调体验优化

针对“不在 Windows 安装 Docker Desktop，源码放置在 Windows 文件系统供编辑器直接修改，在 WSL 内置原生 Docker Engine 中运行 `dev-scaffold/` 与验证门禁”的真实开发拓扑：

- **`dev-scaffold/compose.yaml` 缓存与锁文件完全隔离**：确保容器内 `node_modules`、`.pnpm-store`、Vite 预构建缓存（`cacheDir`）以及 Go 的 `GOMODCACHE` / `GOCACHE` / `.cache/go.work` 全部挂载在 WSL 原生 Linux 命名卷或容器内部路径，绝不反向写回 `/mnt/d/...` 宿主机挂载目录（既避免跨 9P 文件系统海量小文件 I/O 拖慢 10 倍，又避免 Linux 二进制污染 Windows 工作树）；
- **跨文件系统监听稳态**：在 `dev-scaffold/.env.example` 中提供清晰的 WSL `/mnt/*` 挂载轮询间隔可选参数（如 `CHOKIDAR_USEPOLLING` / Vite watch 配置开关），确保在 Windows 编辑器保存文件时 WSL 容器内 Air 与 Vite HMR 稳定秒级触发；
- **1C1G 生产容器内存预算守卫**：保持 `deploy/compose/docker-compose.yml` 默认仅启动 `kanri-backend`、`kanri-web`、`kanri-console` 三轻量服务（纯 Go 静态二进制 + 静态资源高压缩传输，`gotenberg` 与 `onlyoffice` 严格隔离在可选 `office-render` / `office-edit` profile 中），确保在 1C1G + 外置对象存储（如自建 SeaweedFS S3 桶）环境下长期平稳运行零 OOM。
