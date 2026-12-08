# Contract Surface Lock (`tools/surfacecheck`)

`surfacecheck` scans all extension manifests, `openapi.yaml` fragments, declared configuration keys, `storage.descriptors` and `storage.drivers` SPI contributions, and persisted datastore record struct tags (`ds` with `json` fallback in persistence packages), maintaining the deterministic Schema v2 lock file `backend/docs/specs/surface-lock.json`.

## Commands

Run inside `backend/`:

```sh
# Verify the working tree matches the committed surface lock
make surface-check

# Refresh the lock after additive changes (new route, descriptor, driver, or optional field)
./tools/go --fast run ./tools/surfacecheck record

# Breaking removals or renames require a bounded upgrade guide
./tools/go --fast run ./tools/surfacecheck record -upgrade-guide docs/changelog/upgrades/v2-example.md
```

Upgrade guides must stay within 500 whitespace tokens (2,500 characters) and contain `## 变更`, `## 迁移`, and `## 回切与双向兼容`.
