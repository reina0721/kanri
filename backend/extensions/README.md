# Kanri 后端扩展模块体系（`backend/extensions/`）

后端所有基础设施适配与业务能力均封装在彼此隔离的扩展叶（Leaf）中，按严格的单向层级组织：

```text
domains (3)  >=  platform (2)  >=  integrations (1)  >=  system (0)
```

## 扩展叶目录构成

- `extension.go`：仅声明单元构造与接线的薄注册入口（注册期保持零 I/O、零环境变量读取、零后台协程启动）。
- `extension.json`：v2 扩展清单，声明依赖能力（`requires`）、提供能力（`provides`）、被动插槽接收（`accepts`）、插槽贡献（`contributes`）及配置键集合（`config`）。
- `openapi.yaml`：领域叶自治维护的 OpenAPI 3.1 契约片段，与贡献至 `transport.http.routes` 的路由保持 1:1 闭合。
- `internal/`：叶内私有业务用例、HTTP 适配层、五语种语义错误词条（`internal/locales/`）与持久层仓储（`internal/store/`）。

## 跨叶协作与存储隔离边界

- 扩展叶之间不直接导入兄弟叶的 Go 包；跨叶调用由消费叶就地声明最小窄接口，经 `extcatalog generate` 静态具名绑定至 `extensions/catalog/<profile>/catalog_gen.go`。
- 第三方数据库、缓存、对象存储与消息总线驱动严格收敛在 `extensions/integrations/*/internal/` 内，以厂商中立的 `SlotID` 向 `storage.drivers@1` 插槽注册。
- 持有持久化数据的扩展叶向 `storage.descriptors@1` 插槽贡献 `storage.DomainDescriptor`，并统一通过 `contracts/infra/datastore`（`datastore.Router` 与 `datastore.Handle`）访问存储。详见[异构多存储拓扑与持久层规范](../docs/specs/storage-topology-and-datastore.md)。
