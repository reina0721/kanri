# @dokidoki/host-ports

跨端宿主能力窄接口与 Web 默认适配实现，用于隔离认证凭据模式、导航转场降级、抗崩溃本地存储、窗口几何安全区、硬件媒体键与系统分享差异。

## 模块分工

- `src/ports/`：纯 TypeScript 接口契约（`AuthSessionPort`、`NavigationPort`、`ResilientStoragePort`、`ViewportPort`、`MediaBridgePort`、`PushSharePort`、`FileHandlePort`），禁止依赖 React 与视图框架。
- `src/adapters-web/`：浏览器宿主适配实现，对 `ResilientStoragePort` 强制施加 `64 KiB` JSON 上限并拦截 `Blob`/`File`/`ArrayBuffer`。
