# Kanri Backend Architecture Overview

## 1. Four-Quadrant Extension Kernel

Kanri inherits a strict four-quadrant dependency architecture enforced statically at compile and test time (`tests/arch/`):

```
domains (3)  >=  platform (2)  >=  integrations (1)  >=  system (0)
```

- **Zero Cross-Leaf Go Imports**: Domain leaves NEVER import each other's Go packages (not even `api/`). Sibling leaves communicate exclusively through `extcatalog` manifest v2 named bindings (`requires`/`provides`/`accepts`/`contributes`) and Go structural interfaces with unnamed struct aliases.
- **Strictly Acyclic Unit DAG**: Even tightly collaborating domains (`access/acl` and `library/spaces`) remain strictly acyclic by splitting read-only metadata lookup into a zero-domain-dep unit (`domains.spaces.node-lookup`) consumed by `domains.acl.http`, while `domains.spaces.store` consumes `acl.evaluator@1` and `acl.space-lifecycle@1`.
- **Provable Leaf Independence**: Physically deleting `extensions/domains/sync/desktop` and dropping `domains.sync.*` from `serverfull/profile.json` regenerates and cold-builds `cmd/server` with zero remaining symbols or embedded strings (`TestSyncDesktopPhysicalRemoval`).

## 2. Storage & Versioning Model (Native CAS Snapshot Tree)

- **Content-Addressable Blobs (`storage/blobs`)**: Every uploaded file is verified by SHA-256 and stored immutably at `blobs/<h[:2]>/<h[2:4]>/<h>`. Identical uploads across spaces, folders, versions, or desktop sync batches deduplicate instantaneously with zero extra object writes.
- **Stable Node IDs (`library/spaces`)**: Every folder and file receives a permanent UUIDv7 `nodeId`, `parentId`, and materialized `ancestorIds` path array. Moving or renaming a folder updates `ancestorIds` in a single MongoDB Snapshot Transaction while keeping all attached node ACL rules intact.
- **Atomic Space Revisions**: Every web edit, upload, rename, move, delete, restore, or desktop sync batch increments `kb_spaces.headRevision` atomically and appends one immutable `kb_space_revisions` record plus immutable `kb_node_versions` entries for modified files.
- **Soft-Delete Trash & Two-Phase Orphan GC**: Deleting a node marks `deletedAt` and moves it to Trash (preserving `originalParentId` & `originalPath`). Only after permanent purge or retention expiry (`spaces.trash-purge`) does `blobs.gc-sweep` mark unreferenced blobs `gcPendingAt` and physically delete them after a 7-day safety grace window.

## 3. Fine-Grained ACL Evaluation Engine (`access/acl`)

- **12 Atomic Capabilities**: `browse`, `preview`, `download`, `create`, `edit`, `rename_move`, `delete`, `history_view`, `history_restore`, `sync_push`, `share`, `manage_acl`.
- **Evaluation Chain**: Starting at `[spaceRoot, ancestor_1, ..., ancestor_k, targetNode]`:
  1. Walk backwards from `targetNode` to stop at the nearest ancestor with `inheritParent: false` (Break Inheritance barrier).
  2. Collect all rules matching the caller (`all_users`, caller's direct + ancestor `teamIds` from `org/teams`, or caller's `user` ID).
  3. Compute `effective = union(allow) \ union(deny)` — **Explicit Deny always wins**.
  4. For folders where the user lacks `browse` directly, if any descendant grants `browse`, the folder is marked `traverseOnly: true` so the user can navigate strictly along that path with **zero sibling visibility**.
  5. Unauthorized/invisible spaces and nodes return `404 Not Found` to prevent existence leakage.
- **Combined Epoch Invalidation**: `SpaceACLEpoch = spaceEpoch + orgTeamMembershipEpoch`. Any rule change, inheritance toggle, or department membership edit immediately bumps `SpaceACLEpoch`, invalidating caches, broadcasting `space.acl_changed`, and alerting desktop clients (`aclChanged: true`, `fullResyncRequired: true`).

## 4. Desktop Folder Sync Protocol (`sync/desktop`)

1. **Device Binding**: Windows client registers via `kr_pat_` token (`sync:pull`, `sync:push`), receiving a revocable `clientId`.
2. **Pull (`manifest` / `changes`)**: Returns only folders (`browse` or `traverseOnly`) and files granting **both** `browse` AND `download`. Preview-only confidential files never leave the server.
3. **Pre-Flight Dry-Run (`plan`)**: Validates Windows naming rules, per-path `sync_push` + op capability ACLs, optimistic version conflicts, and CAS deduplication, automatically minting upload grants for only the missing SHA-256 blobs.
4. **Atomic Commit (`commit`)**: Applies the entire directory batch inside one MongoDB Snapshot Transaction under one of 4 conflict policies (`abort`, `skip_conflicts`, `overwrite_remote`, `keep_renamed`), recording a rollbackable `sync_batch`.
