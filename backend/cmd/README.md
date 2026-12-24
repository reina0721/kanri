# Kanri 后端可交付进程（`backend/cmd/`）

后端所有可执行程序均为零业务逻辑的薄启动入口，直接委派给 `extensions/catalog/` 下对应的静态生成发行选集：

| 进程目录 | 静态选集 | 进程形态 | 核心职责 |
| --- | --- | --- | --- |
| `cmd/server` | `serverfull` | 常驻服务 | 主在线 HTTP/HTTPS API 服务：身份与双因素认证、个人访问令牌与 RBAC、组织部门树、CAS 对象存储与预览/下载安全流闸口、细粒度 ACL 引擎、知识空间修订/回收站/分享、桌面同步接口、实时中心与站点治理 |
| `cmd/realtime-gateway` | `realtimegateway` | 常驻服务 | 可水平扩展的无状态 SSE / WebSocket 边缘实时网关，向 Web 工作区与桌面同步端推送 `space.updated`、`space.acl_changed` 等实时事件 |
| `cmd/async-worker` | `asyncworker` | 常驻服务 | 后台重型异步作业进程，负责领域事件发件箱投递、两阶段孤儿 CAS 对象回收、过期回收站永久清理及导入/检索任务 |
| `cmd/data-maintenance` | `datamaintain` | 单次命令行 | 数据库索引巡检、数据保留期清扫、备份恢复与离线数据修复工具 |
| `cmd/system-updater` | `systemupdater` | 宿主机守护 | 独立于主进程的宿主机代际发布守护程序，支持签名校验与就绪探针失败自动回滚 |
