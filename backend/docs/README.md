# Kanri Backend Documentation

- **Architecture & Protocols**
  - [Backend Architecture Overview](architecture/overview.md)
  - [HTTP Envelope, Auth, PAT Scopes & Streaming Security Spec](specs/http-and-auth.md)
- **Feature Checklists (All Four Components)**
  - [Backend — Implemented Features](plans/backend-features-implemented.md)
  - [Backend — Unimplemented Roadmap](plans/backend-features-unimplemented.md)
  - [Web User Client — Feature Checklist](plans/web-features-unimplemented.md)
  - [Windows Desktop Client — Feature Checklist](plans/desktop-win-features-unimplemented.md)
  - [Web Management Console — Feature Checklist](plans/console-features-unimplemented.md)
- **Known Issues & Defect Backlog**
  - [Cross-Component Known Issues](plans/known-issues.md)
- **OpenAPI 3.1 Contract**
  - Regenerate on demand via `./tools/go run ./tools/extcatalog openapi -root . -profile serverfull -out openapi.yaml`
