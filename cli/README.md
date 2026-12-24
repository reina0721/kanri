# Kanri 命令行客户端（`cli/`）

`kanri-cli` 是面向知识库自动化运维、CI/CD 文档持续发布、外部知识库归档导入与服务健康巡检的跨平台纯静态命令行工具。

## 认证配置

支持使用个人访问令牌（`kr_pat_...`）或 OAuth 2.0 服务账号（`client_credentials`）登录：

```sh
kanri-cli auth login --server https://kb.example.com --token kr_pat_...
kanri-cli auth login --server https://kb.example.com --client-id sa_... --client-secret kr_sec_...
```

在无状态 CI/CD 流水线中，可直接通过环境变量 `KANRI_SERVER`、`KANRI_TOKEN`、`KANRI_CLIENT_ID`、`KANRI_CLIENT_SECRET` 覆盖本地保存的凭据配置。

## 常用命令

| 命令 | 用途 |
| :--- | :--- |
| `kanri-cli auth login \| status \| logout` | 保存、查看或清除本地认证凭据 |
| `kanri-cli spaces list` | 列出当前身份有权限访问的知识空间 |
| `kanri-cli publish --space <id> --dir <dir> [--prefix <path>] [--dry-run]` | 基于 SHA-256 内容寻址去重与原子同步事务将本地目录发布至目标空间 |
| `kanri-cli import --space <id> --format <notion\|confluence\|yuque\|obsidian\|markdown_zip> --file <zip>` | 上传归档包并触发后台异步知识库导入作业 |
| `kanri-cli maintenance health \| ai-reindex` | 检查服务端探针健康状态或触发语义向量重索引 |
| `kanri-cli version` | 输出编译注入的版本与构建元数据 |

任意子命令均可附加 `--json` 参数获取结构化机器可读输出。

## 快速开始与构建测试

```sh
cd cli
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o kanri-cli ./cmd/kanri-cli
```
