# Kanri Management Console (`console/`)

Enterprise governance console for Kanri (employees, hierarchical departments/teams, spaces, fine-grained ACL center, desktop sync fleet, RBAC, compliance audit logs, heterogeneous multi-store topology management at `/storage`, and runtime operations), adapted from `satnaing/shadcn-admin` (MIT, see `LICENSE.upstream`).

## Local Development

The development proxy uses `http://127.0.0.1:30000` by default. To use another backend, copy [`.env.example`](.env.example) to `console/.env.local` and set `KANRI_API_TARGET` to the backend origin (for example, `https://api.example.com`). A value set in the shell takes precedence. Restart `pnpm dev` after changing the target.

```sh
cd console
pnpm install
pnpm dev      # http://localhost:5174 (proxies /api)
pnpm build
pnpm test
```
