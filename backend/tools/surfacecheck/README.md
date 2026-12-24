# 对外契约表面兼容锁（`tools/surfacecheck`）

`surfacecheck` 静态扫描全部扩展清单（`extension.json`）、`openapi.yaml` 契约片段、声明的配置键、`storage.descriptors` 与 `storage.drivers` 存储插槽贡献，以及持久化结构体字段标签（`ds` 标签及持久层包内的 `json` 回退标签），维护确定性的 Schema v2 兼容性基线锁文件 `backend/docs/specs/surface-lock.json`。

## 常用命令

在 `backend/` 目录下运行：

```sh
# 校验当前工作树与已提交的表面兼容锁是否完全一致
make surface-check

# 新增兼容变更（新路由、新描述符、新驱动或可选字段）后刷新表面锁
./tools/go --fast run ./tools/surfacecheck record

# 发生破坏性删除或重命名时，需显式绑定升级迁移指南刷新表面锁
./tools/go --fast run ./tools/surfacecheck record -upgrade-guide docs/changelog/upgrades/v2-example.md
```

升级迁移指南需控制在 500 词（2,500 字符）预算以内，并完整包含 `## 变更`、`## 迁移` 与 `## 回切与双向兼容` 三个章节。
