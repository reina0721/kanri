# Kanri Backend Executables

All Kanri backend executables are thin entrypoints delegating directly to a static generated catalog profile under `extensions/catalog/`:

| Command | Profile | Role | Responsibility |
| --- | --- | --- | --- |
| `cmd/server` | `serverfull` | Daemon | Main HTTPS API server: Auth/PAT/RBAC, Org Teams, CAS Blob Storage & Preview/Download Streaming Gates, Fine-Grained ACL Engine, Knowledge Spaces & Versioning/Trash/Share, Desktop Folder Sync API, Realtime Hub, Site Ops |
| `cmd/realtime-gateway` | `realtimegateway` | Daemon | Horizontally scalable SSE / WebSocket gateway pushing `space.updated` and `acl.changed` events to web and Windows desktop clients |
| `cmd/async-worker` | `asyncworker` | Daemon | Background heavy worker executing two-phase CAS orphan blob GC and expired Trash permanent purges |
| `cmd/data-maintenance` | `datamaintain` | One-shot CLI | Database index inspection, retention sweeps, and offline data repair |
| `cmd/system-updater` | `systemupdater` | Supervisor | Isolated release-generation supervisor for zero-downtime host upgrades |
