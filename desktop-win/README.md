# Kanri Windows 桌面同步客户端（`desktop-win/`）

`desktop-win/` 实现 Kanri 的 Windows 双向文件夹同步客户端与云端按需水合集成，编译产出两个纯静态（`CGO_ENABLED=0`）原生可执行程序：

- `kanri-desktop.exe`：基于 Wails v3 构建的系统托盘桌面程序，内嵌 React 19 悬浮交互面板、Windows 凭据管理器存储、递归文件系统监听与资源管理器右键菜单快速分发入口。
- `kanri-syncd.exe`：由 Windows 服务控制管理器托管的无界面后台同步服务（`KanriSyncDaemon`），通过当前用户专属 SDDL 命名管道对外暴露同一套同步状态机。

## 架构

```mermaid
flowchart LR
    UI["frontend/\nReact 19 + Tailwind v4 + i18next"] --> App["internal/app\nWails v3 托盘 + 事件总线 + /api/desktop/*"]
    Explorer["Windows 资源管理器集成\nHKCU 右键菜单 + 导航窗格 + kanri:// + CFAPI"] --> IPC["internal/ipc\n命名管道 (SDDL 权限隔离)"]
    App --> Profiles["internal/profiles\n多账号并发配置协调器"]
    Profiles --> Engine["internal/engine\n双向增量同步 + 云端按需水合"]
    IPC --> Profiles
    Engine --> State["internal/state\n纯 Go SQLite WAL 状态库"]
    Engine --> Creds["internal/credstore\nWindows 凭据管理器"]
    Engine --> Watch["internal/watcher + internal/scanner\n递归监听 + NTFS FileIndex 移动检测"]
    Engine --> Transfer["internal/transfer\n分片断点续传 + Range 下载 + 令牌桶限速"]
    Engine --> RT["internal/realtime\nWebSocket -> SSE -> 动态轮询降级"]
    Engine --> API["internal/api\nKanri REST 客户端 + RFC 8252 PKCE"]
```

## 目录结构

- `cmd/kanri-desktop/`：Wails v3 桌面托盘主入口，支持 `<20ms` 的 `--shell-action` / `--uri` / `--quit` 命名管道快路径，以及 `--post-install` / `--pre-uninstall` / `--repair-integration` 系统集成生命周期命令。
- `cmd/kanri-syncd/`：Windows 后台服务守护入口（`--install`、`--uninstall`、`--start`、`--stop`、`--status`、`--service`）。
- `cmd/kanri-pack/`：纯 Go 构建打包工具，自动嵌入 PE 多尺寸图标、版本元数据与 DPI/长路径清单（`internal/winresgen`），按需调用 `signtool.exe` 签名，产出免提权一键 NSIS 安装包、企业级 WiX v4 MSI、便携 ZIP、`SHA256SUMS` 与 `desktop-update-feed-<channel>.json`。
- `internal/api/`：强类型后端 HTTP 客户端（覆盖 `site/config`、`sync/*`、`storage/uploads*`、`download-session`、`shares`、`realtime/tickets`）。
- `internal/auth/`：基于 `127.0.0.1:<port>/callback` 的 RFC 8252 浏览器回环 PKCE 登录与授权码手工回退流程。
- `internal/config/`：本地 `preferences.json` 偏好读写，自动受服务端 `sync.clients` 动态上限钳制。
- `internal/credstore/`：基于 Windows Credential Manager（`wincred`）的按账号隔离令牌存储，磁盘零明文凭据落盘。
- `internal/engine/`：双向同步协调核心，涵盖基线清单拉取、增量游标演进、ACL 纪元重算、三阶段 `plan -> upload -> commit` 推送、4 种冲突裁决策略、CFAPI 云端文件按需水合与释放空间脱水、Windows Hello 生物识别缓存、离线队列恢复、批次一键回滚与远端擦除执行。
- `internal/ignore/`：`.kanriignore`、Office/Windows 临时锁文件内置规则及服务端下发忽略模式的通配匹配器。
- `internal/ipc/`：受当前登录用户 SDDL ACL 保护的 Windows 命名管道 HTTP 服务端与客户端。
- `internal/profiles/`：多账号多服务器并发同步协调器（`profiles.json`），隔离各账号数据库与凭据并聚合全局托盘状态。
- `internal/realtime/`：WebSocket 优先、SSE 次选、动态轮询兜底的三级实时通知订阅器。
- `internal/scanner/`：`size + mtime` 快速增量扫描、流式 SHA-256 计算与基于 NTFS `FileIndex` 的本地移动/重命名识别。
- `internal/state/`：纯 Go SQLite WAL 本地索引与队列状态持久层。
- `internal/transfer/`：有界并发分片上传与断点续传下载器，支持 S3 直传失败回退与令牌桶带宽限速。
- `internal/updater/`：Ed25519 签名更新源校验与原子自更新器。
- `internal/watcher/`：基于 `ReadDirectoryChangesW` 的递归目录变更监听与自身写入回声抑制。
- `internal/winint/`：Win32 与外壳集成（`cldapi.dll` Cloud Files 按需水合与状态徽章、`credui.dll` Windows Hello 验证、`kanri://` 协议、资源管理器侧边导航栏与级联右键菜单、开机自启及系统语言检测）。
- `internal/winpath/`：Unicode NFC 规范化、跨平台非法文件名预检与 `\\?\` 超长路径转换。
- `frontend/`：基于 React 19、TypeScript、Tailwind CSS v4 与五语种词包的托盘悬浮面板前端。
- `packaging/`：NSIS 安装脚本、WiX v4 MSI 描述文件与 MSIX 稀疏包清单。

## 服务端动态同步策略治理

客户端运行行为受管理控制台 `sync.clients` 命名空间动态管辖，并通过 `GET /api/v1/site/config`（`data.sync`）公开下发，本地用户偏好不会突破服务端设定的安全上限：

- **认证与准入**：`desktopSyncEnabled`、`allowBrowserAuth`、`authSessionTtlSeconds`、`desktopTokenExpiryDays`、`requireRegisteredClientId`。
- **调度与同步范围**：`defaultSyncMode`、`allowAutoSync`、`autoSyncDebounceMs`、`fullScanIntervalMinutes`、`pollFallbackSeconds`、`ignoredFilenamePatterns`、`allowSelectiveSubtreePull`。
- **传输与批次上限**：`multipartThresholdMb`、`multipartChunkSizeMb`、`maxConcurrentUploads`、`maxConcurrentDownloads`、`maxUploadRateKbps`、`maxDownloadRateKbps`、`maxOpsPerBatch`、`planTtlMinutes`。
- **终端安全与系统集成**：`remoteWipePolicy`（`prompt` / `wipe_metadata_only` / `wipe_local_files`）、`desktopMinAppVersion`、`desktopUpdateChannel`、`allowWindowsServiceMode`、`allowExplorerIntegration`、`allowOnDemandHydration`、`defaultHydrationMode`（`full` / `on_demand`）、`allowMultiAccount`、`allowWindowsHelloUnlock`、`windowsHelloCacheMinutes`。

## 快速开始与常用命令

构建并验证内嵌托盘前端（可在 Linux 或 Windows 环境执行）：

```sh
cd desktop-win/frontend
pnpm install
pnpm run lint
pnpm run test
pnpm run build
```

在 Windows 环境运行同步引擎单测、端到端测试并编译双静态二进制（`CGO_ENABLED=0`）：

```sh
cd desktop-win
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H=windowsgui" -o dist/kanri-desktop.exe ./cmd/kanri-desktop
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/kanri-syncd.exe ./cmd/kanri-syncd
```

## 打包与签名发布

在 `desktop-win/` 下运行纯 Go 打包器生成嵌入 PE 图标/版本资源的安装产物、校验文件与自动更新源清单（配置 `KANRI_WIN_CERT_PFX` 或 `KANRI_WIN_CERT_THUMBPRINT` 时自动执行 Authenticode 数字签名）：

```sh
cd desktop-win
go run ./cmd/kanri-pack -version 0.1.0-rc.25 -channel preview -arch amd64 -out dist
```
