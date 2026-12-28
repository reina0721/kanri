# desktop-win/AGENTS.md — Kanri Windows Desktop Sync Client Guide

本文件说明 `desktop-win/` Windows 桌面双向同步客户端与后台服务守护进程（`kanri-desktop.exe` Wails v3 托盘应用 + `kanri-syncd.exe` Windows SCM 服务 + `kanri-pack` 纯 Go 打包器）的架构边界、宿主特权隔离与双环境验证入口。顶层思考与团队创作心性遵循 [`autonomous-thinking-and-breakthrough`](../.agents/skills/autonomous-thinking-and-breakthrough/SKILL.md) 与 [`creator-craft-ethos`](../.agents/skills/creator-craft-ethos/SKILL.md)；Go 并发与系统生命周期协同 [`master-go-pike-cox`](../.agents/skills/master-go-pike-cox/SKILL.md)、[`master-systems-hashimoto-fitzpatrick`](../.agents/skills/master-systems-hashimoto-fitzpatrick/SKILL.md)、[`kanri-arch-lifecycle-review`](../.agents/skills/kanri-arch-lifecycle-review/SKILL.md) 与 [`kanri-test-reliability`](../.agents/skills/kanri-test-reliability/SKILL.md)；嵌入式 React 19 托盘界面协同 [`frontend-design-mindset`](../.agents/skills/frontend-design-mindset/SKILL.md)、[`master-craft-rauno-emil`](../.agents/skills/master-craft-rauno-emil/SKILL.md) 与 [`master-react-abramov-vercel`](../.agents/skills/master-react-abramov-vercel/SKILL.md)。

## 一、工作区核心边界与运行不变量

1. **纯 Go 零 CGO 构建与跨平台同步内核 / Win32 宿主窄接口分离**：
   - `kanri-desktop.exe`、`kanri-syncd.exe` 与 `kanri-pack` 全程保持 `CGO_ENABLED=0` 纯静态编译；
   - 平台无关的同步状态机（SHA-256 CAS 增量扫描、`plan` 冲突与 ACL 预检、三阶段原子批次 `commit`、一键批次 `rollback`、多账号 Profile 协调、限速分片传输、`WS -> SSE -> Poll` 实时订阅）与 Windows 专属宿主集成（`internal/winint` 下的 `cldapi.dll` Cloud Files 按需水合、`GetFileInformationByHandle` NTFS FileIndex 移动追踪、`credui.dll` Windows Hello 解锁、注册表上下文菜单及 `internal/credstore` 凭据管理器、`internal/ipc` SDDL 命名管道）保持清晰窄接口隔离，便于在纯单元测试中用确定性替身完整覆盖同步交错时序，并为后续 macOS / Linux 同步端演进留出干净底座。
2. **凭据零明文落盘、服务端策略上限与文件句柄确定性停稳**：
   - 访问令牌与刷新凭据按账号 Profile 命名空间隔离存储于 Windows Credential Manager，本地 SQLite WAL（`internal/state`）与 `preferences.json` 不落盘明文密钥；
   - 本地同步并发度、带宽限速、分片大小、忽略规则、按需水合与远程擦除策略始终受服务端 `GET /api/v1/site/config`（`sync.clients`）下发的组织上限钳制；
   - 递归目录监听（`ReadDirectoryChangesW`）、Named Pipe 服务、传输协程池与 SQLite WAL 连接在配置重载、账号登出、远程擦除或进程退出时执行有界排空并等待彻底停稳关闭，针对 Windows 文件句柄异步释放延迟（共享冲突 errno `5`/`32`/`33`）执行受控短重试，防止自写回声死循环或卸载残留文件锁。
3. **双窗托盘界面与五语种一致性**：
   - 位于 `frontend/apps/desktop-win`（基于 `@kanri/design-system` 构建并输出至 `desktop-win/internal/webui/dist` 供 Go `//go:embed` 内嵌）的 Wails v3 双窗与 `460×680` 托盘浮窗聚焦即时状态可读性（同步进度、待决冲突 Diff 决策、空间选择与多账号切换），对齐 `en`、`zh-Hans`、`zh-Hant`、`ja`、`ko` 五语种词条、等宽传输速率数字（`tabular-nums`）与高对比无障碍焦点。前端边界见 [`frontend/AGENTS.md`](../frontend/AGENTS.md)，原生目录说明见 [`README.md`](README.md)。

## 二、验证命令

| 环境与范围 | 命令 |
|---|---|
| **嵌入式双窗与托盘前端**（Linux 环境，产物写入 `desktop-win/internal/webui/dist`） | `pnpm --dir frontend run test:arch && pnpm --dir frontend run typecheck && pnpm --dir frontend run build:desktop` |
| **Go 同步引擎、IPC 与 Win32 集成单测**（Windows 环境的 `desktop-win/`） | `CGO_ENABLED=0 go test -count=1 ./...` |
| **双二进制静态构建校验**（Windows 环境的 `desktop-win/`） | `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H=windowsgui" -o dist/kanri-desktop.exe ./cmd/kanri-desktop` 与 `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/kanri-syncd.exe ./cmd/kanri-syncd` |
