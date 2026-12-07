# 本地多架构构建与供应链审计工具（`tools/localrelease`）

[← 命令入口说明](../../cmd/README.md) · [九进程运维与发布手册](../../docs/guides/operations-and-release.md)

`localrelease` 枚举 `backend/cmd/` 下的全部可执行入口，静态校验每个命令导入唯一的发行选集（`extensions/catalog/<profile>`），构建跨平台无 CGO 静态二进制，并执行离线漏洞调用图扫描、CycloneDX SBOM 生成与第三方许可证探测。[构建主流程](main.go) · [输入闭包散列](inputs.go)

## 构建与审计命令

在 `backend/` 目录下执行（定义见 [`Makefile`](../../Makefile) 与 [`tools/devgo`](../devgo/README.md)）：

| 目的 | 命令 |
|---|---|
| 构建本机、`linux/amd64` 与 `linux/arm64` 产物 | `make release` |
| 仅构建当前宿主机平台产物 | `make release-host` |
| 仅构建指定 Linux 架构（`amd64` 或 `arm64`） | `make release-amd64` |
| 构建全量产物并执行漏洞、SBOM 与许可证审计 | `make release-audit` |
| 单独复核已构建产物 | `./tools/go run ./tools/localrelease -audit` |
| 生成离线 Ed25519 发布签名密钥对（JSON） | `./tools/go run ./tools/localrelease -keygen` |
| 将 `dist/` 产物打包签名为 `Update Feed v1` 静态更新源 | `./tools/go run ./tools/localrelease -publish-feed -version 1.3.0 -channel stable` |

## 产物清单、构建隔离与审计边界

1. **产物命名与校验**：每个目标平台在 `backend/dist/` 下产出九个独立可执行文件（`server` 前缀为 `kanri-<os>-<arch>`，其余 `realtime-gateway`、`async-worker`、`media-worker`、`data-maintenance`、`video-index-worker`、`video-index-ops`、`mail-delivery-ops`、`system-updater` 按各自命令名加平台后缀，Windows 附 `.exe`）及 `release-<os>-<arch>.json`。上线或回切前先核对 `Binaries[].SHA256` 再启动进程。
2. **源码闭包指纹（`SourceSHA256`）**：清单记录当前 Git `Revision`、`Dirty` 状态，以及按该命令真实编译闭包内全部 Go/汇编/`embed` 文件、三模块 `go.mod`、`backend/go.sum` 与对应 `profile.json` 计算的 `SourceSHA256`、`ProfileSHA256`、`BindingSHA256`。构建前后两次重算，构建期间源文件发生变动立即报错退出。
3. **确定性编译参数**：每个目标先通过 `extcatalog check`，再以只读模块、`CGO_ENABLED=0`、`-trimpath`、`-buildvcs=false`、`-ldflags=-w` 编译（基线指令集 `amd64 v1` 与 `arm64 v8.0`），剥离 DWARF 调试段并保留符号表供静态漏洞调用图分析。[容器多阶段构建定义](../../Dockerfile) · [本地 Go 工作区](../workspace/main.go)
4. **离线漏洞与符号核验**：[`audit.go`](audit.go) 与 [`symbols.go`](symbols.go) 执行三模块 `go mod verify`，下载完整公开 [Go 漏洞库](https://go.dev/security/vuln/) 快照后通过本地文件 URL 扫描源码调用图与各二进制实际可解析符号（不向外上传私有包名或产物），结果写入 `dist/audit/summary.json`。
5. **SBOM 与许可证探测**：[`licenses.go`](licenses.go) 调用固定版本 [CycloneDX](https://github.com/CycloneDX/cyclonedx-gomod) 生成逐产物 `*.cdx.json`，并使用 [go-license-detector](https://github.com/go-enry/go-license-detector) 对运行时第三方模块与标准库的许可文本输出 `licenses.json` 供合规复核。[CI 自动化定义](../../../.github/workflows/backend.yml)
