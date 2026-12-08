# Kanri Backend Extensions (`extensions/`)

All backend capabilities live inside isolated extension leaves organized into four strict dependency tiers:

```
domains (3)  >=  platform (2)  >=  integrations (1)  >=  system (0)
```

## Leaf Structure

- `extension.go`: Thin registration entry declaring unit wiring only (no I/O, environment reads, or goroutines during registration).
- `extension.json`: Manifest v2 declaring `requires`, `provides`, `accepts`, `contributes`, and declared `config` keys.
- `openapi.yaml`: Per-leaf OpenAPI 3.1 fragment matching contributed `transport.http.routes` 1:1.
- `internal/`: Private domain use cases, HTTP adapters, 5-locale error catalogs (`internal/locales/`), and datastore persistence (`internal/store/`).

## Cross-Leaf and Storage Boundaries

- Leaves never import sibling leaves' Go packages. Cross-leaf collaboration uses narrow local interfaces statically wired by `extcatalog generate` into `extensions/catalog/<profile>/catalog_gen.go`.
- Vendor database, cache, blob, and pub/sub SDKs are confined to `extensions/integrations/*/internal/` and register through SPI slot `storage.drivers@1` under vendor-neutral `SlotID`s.
- Persistence-owning leaves contribute a `storage.DomainDescriptor` to SPI slot `storage.descriptors@1` and access databases exclusively through `contracts/infra/datastore` (`datastore.Router` and `datastore.Handle`). See [Multi-Store Topology and Datastore Specification](../docs/specs/storage-topology-and-datastore.md).
