# 多架构静态发布与供应链审计（`tools/localrelease`）

[← 返回可交付进程说明](../../cmd/README.md) · [后端架构总览](../../docs/architecture/overview.md)

`localrelease` 枚举 `backend/cmd/` 下的全部可执行入口，校验每个入口仅导入单一静态生成选集（`extensions/catalog/<profile>`），交叉编译 `CGO_ENABLED=0` 纯静态二进制产物，并执行调用图级漏洞扫描、CycloneDX 软件物料清单（SBOM）生成与第三方开源许可证合规检测。[主流水线](main.go) · [输入闭包指纹](inputs.go)

## 常用命令

在 `backend/` 目录下运行（标准目标登记于 [`Makefile`](../../Makefile) 与 [`tools/devgo`](../devgo/README.md)）：

| 用途 | 命令 |
| --- | --- |
| 构建当前宿主机、`linux/amd64` 与 `linux/arm64` 全套产物 | `make release` |
| 仅构建当前宿主机平台产物 | `make release-host` |
| 构建指定 Linux 架构产物（`amd64` 或 `arm64`） | `make release-amd64` |
| 构建全套产物并执行漏洞扫描、SBOM 生成与许可证审计 | `make release-audit` |
| 对已构建产物单独复跑供应链安全审计 | `./tools/go run ./tools/localrelease -audit` |
| 离线生成 Ed25519 发布签名密钥对（JSON） | `./tools/go run ./tools/localrelease -keygen` |
| 打包并签名 `dist/` 产物为 `Update Feed v1` 更新源清单 | `./tools/go run ./tools/localrelease -publish-feed -version 1.3.0 -channel stable` |

## 产物清单、构建隔离与审计范围

1. **产物清单与摘要核验**：每个目标平台在 `backend/dist/` 下产出 5 个可执行程序（`server` 输出为 `kanri-<os>-<arch>`，其余为带平台后缀的 `realtime-gateway`、`async-worker`、`data-maintenance` 与 `system-updater`，Windows 平台附带 `.exe`）及对应的 `release-<os>-<arch>.json`，部署与回退前校验 `Binaries[].SHA256`。
2. **源码编译闭包指纹（`SourceSHA256`）**：发布清单记录 Git `Revision`、`Dirty` 状态，以及覆盖编译闭包内全部 Go/汇编/`embed` 文件、三份 `go.mod`、`backend/go.sum` 与 `profile.json` 的哈希摘要（`SourceSHA256`、`ProfileSHA256`、`BindingSHA256`）；构建中途若源码发生变动则立即中止报错。
3. **确定性静态编译参数**：每次构建前先执行 `extcatalog check`，随后以只读模块模式、`CGO_ENABLED=0`、`-trimpath`、`-buildvcs=false` 与 `-ldflags=-w`（`amd64 v1` 与 `arm64 v8.0`）执行编译，剥离 DWARF 调试段并保留符号表供调用图级漏洞可达性分析。[容器构建定义](../../Dockerfile) · [本地工作区生成](../workspace/main.go)
4. **漏洞可达性与二进制符号核验**：[`audit.go`](audit.go) 与 [`symbols.go`](symbols.go) 跨三模块运行 `go mod verify`，拉取公开 [Go 漏洞数据库](https://go.dev/security/vuln/) 快照，在本地扫描源码调用图与二进制解析符号并输出 `dist/audit/summary.json`。
5. **SBOM 与许可证检测**：[`licenses.go`](licenses.go) 调用固定版本的 [CycloneDX](https://github.com/CycloneDX/cyclonedx-gomod) 生成逐二进制 `*.cdx.json` 物料清单，并通过 [go-license-detector](https://github.com/go-enry/go-license-detector) 输出 `licenses.json`。
