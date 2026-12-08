# Kanri Management Console (`console/`)

Enterprise governance console for Kanri (employees, hierarchical departments/teams, spaces, fine-grained ACL center, desktop sync fleet, RBAC, compliance audit logs, heterogeneous multi-store topology management at `/storage`, and runtime operations), adapted from `satnaing/shadcn-admin` (MIT, see `LICENSE.upstream`).

## Local Development

```sh
pnpm install
pnpm dev      # http://localhost:5174 (proxies /api to http://localhost:30000)
pnpm build
pnpm test
```
