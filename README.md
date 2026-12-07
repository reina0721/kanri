# Kanri — Intuitive Knowledge & Document Repository

**Kanri** is a modern, enterprise-grade knowledge and document workspace ("资料库") built for ordinary employees and personal teams. Underneath the hood it provides GitHub-level structural rigor—atomic space revisions, immutable file version histories, SHA-256 content-addressable deduplication, soft-delete trash recovery, and clean desktop folder synchronization—without ever exposing confusing git jargon (repositories, branches, commits, rebases) to end users.

## Core Design Principles

1. **Zero Technical Jargon on the Surface, Atomic Order Underneath**: Every space maintains a monotonically increasing revision log and immutable per-file version snapshots backed by MongoDB 8.0 Snapshot Transactions and SHA-256 Content-Addressable Storage (CAS).
2. **Clean Desktop Folder Sync (Not a Messy Cloud Drive)**: Users organize folders locally on Windows just like normal files; the desktop sync protocol scans local deltas, deduplicates by SHA-256, runs pre-flight permission & conflict checks, and commits changes atomically into a single clean revision with one-click rollback.
3. **Ultra-Flexible Fine-Grained ACLs**: No rigid admin-vs-user split. Permissions apply down to Space, arbitrary Folder, or Single File for individuals, hierarchical departments/teams, or all authenticated employees—with 12 atomic capabilities, 7 built-in customizable presets, explicit-deny-wins, inheritance breaking (`inheritParent: false`), implicit path traversal (`traverseOnly: true`) with zero sibling leakage, and an Explain diagnostic API.
4. **Physically Isolated Online Preview vs. Download Gates**: Users with `online_viewer` permission can preview documents inline via short-lived HMAC-signed preview streams (`Cache-Control: no-store`, watermark metadata) while being strictly blocked from both direct downloads (`403`) and desktop sync manifest pulls.

## Repository Layout

- `backend/`: Production Go 1.27 backend (`CGO_ENABLED=0`), strictly modularized into zero-cross-leaf extension units, 6 static catalog profiles, 5 executables, 44+ architecture guard tests, and MongoDB 8.0 replica-set E2E compatibility tests.
- `backend/docs/plans/`: Complete implementation checklists covering:
  - [Backend Implemented Features](backend/docs/plans/backend-features-implemented.md)
  - [Backend Unimplemented Roadmap](backend/docs/plans/backend-features-unimplemented.md)
  - [Web User Client Feature Checklist](backend/docs/plans/web-features-unimplemented.md)
  - [Windows Desktop Client Feature Checklist](backend/docs/plans/desktop-win-features-unimplemented.md)
  - [Web Management Console Feature Checklist](backend/docs/plans/console-features-unimplemented.md)
  - [Known Issues & Defect Backlog](backend/docs/plans/known-issues.md)

## Quick Start (Backend)

```bash
cd backend
make dev-db-up
make test-l1
KANRI_TEST_MONGODB_URI="mongodb://127.0.0.1:27017/?replicaSet=kanri-test" make verify
make release-host
make dev-db-down
```
