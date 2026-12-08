# Kanri Backend Documentation

- **Architecture and Specifications**
  - [Backend Architecture Overview](architecture/overview.md)
  - [Multi-Store Topology and Datastore Specification](specs/storage-topology-and-datastore.md)
  - [HTTP Envelope, Auth, PAT Scopes & Streaming Security Spec](specs/http-and-auth.md)
  - [Contract Surface Lock (Schema v2)](specs/surface-lock.json)
- **Architecture Decisions**
  - [ADR: Heterogeneous Multi-Store Topology and Vendor-Neutral Datastore Layer](changelog/adr/2026-12-08-heterogeneous-multi-store-topology.md)
  - [ADR: Enterprise Document Preview, Full-Text Search, Collaboration, DLP, and Console-Driven Runtime Configuration](changelog/adr/2026-12-08-enterprise-collaboration-search-preview-and-dlp.md)
- **Feature Checklists**
  - [Backend — Implemented Features](plans/backend-features-implemented.md)
  - [Backend — Unimplemented Roadmap](plans/backend-features-unimplemented.md)
  - [Web User Client — Feature Checklist](plans/web-features-unimplemented.md)
  - [Windows Desktop Client — Feature Checklist](plans/desktop-win-features-unimplemented.md)
  - [Web Management Console — Feature Checklist](plans/console-features-unimplemented.md)
- **Known Issues and Defect Backlog**
  - [Cross-Component Known Issues](plans/known-issues.md)
- **OpenAPI 3.1 Contract**
  - Regenerate on demand via `./tools/go run ./tools/extcatalog openapi -root . -profile serverfull -out openapi.yaml`
