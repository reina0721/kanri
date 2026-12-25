# 运行维护与发布

Kanri 后端编译为五个零 CGO 纯静态可执行文件（`server`、`realtime-gateway`、`async-worker`、`data-maintenance`、`system-updater`），支持单机零配置三库 SQLite 起步、运行期无停机存储拓扑热切、一致性加密备份及 Ed25519 签名更新回退。

## 可交付进程与职责分工

| 进程入口 | 静态选集 | 运行职责 |
|---|---|---|
| `cmd/server` | `serverfull` | 主在线 API 服务、鉴权管线、预览与下载安全流闸口 |
| `cmd/realtime-gateway` | `realtimegateway` | 独立 WebSocket / SSE 实时事件与在线状态边缘网关 |
| `cmd/async-worker` | `asyncworker` | 领域事件发件箱投递、两阶段孤儿 CAS 对象回收、过期回收站清理与检索/通知后台作业 |
| `cmd/data-maintenance` | `datamaintain` | 离线模式下的索引巡检、数据保留期清理、修复与备份恢复命令行工具 |
| `cmd/system-updater` | `systemupdater` | 宿主机代际发布守护进程，校验 Ed25519 更新源签名并在就绪探针失败时自动回退上一代产物 |

## 存储热切换、跨引擎迁移与一致性备份

- **零重启拓扑编排**：通过控制台 `/storage`（或 `/api/v1/admin/storage/*` `RequireBearerOnly` 接口）对新增 PostgreSQL、MongoDB、Redis、S3/SeaweedFS 或 NATS 节点执行连通性探测与影响预检，再发起带写围栏与进度检查点的在线数据迁移作业，切换完成后自动触发 `OnSwitch` L1 缓存失效与集群广播。
- **1C1G 轻量 Office 运行策略**：小内存主机默认启用 `client_only`、`officeClientPrefer: true` 与 `officeClientViewerMode: "always_with_overlay"` 将 Word、Excel、PowerPoint 预览卸载至浏览器端 `@silurus/ooxml` WASM 渲染并叠加防下载水印罩；高密 DLP `ForceRaster` 密级可按需启用 `--profile office-render` 走服务端光栅化，在线协同编辑统一收敛至原生云文档与多维表格。
- **一致性备份与审计验真**：支持按需或定时触发跨数据库与 CAS 清单的 AES-256-GCM 分块加密备份及 SHA-256 校验，持久审计日志支持通过 `/api/v1/admin/audit-logs/verify` 在线核验哈希链完整性。

## 静态发布构建与安全审计

在 Linux 环境的 `backend/` 下构建多架构静态产物并执行许可证与漏洞审计：

```sh
cd backend
make release-host
make release-amd64
make release-arm64
make release-audit
```

生产容器部署、Compose 编排、Kubernetes Helm Chart 与反向代理配置详见 [部署文档](../../../deploy/README.md)。
