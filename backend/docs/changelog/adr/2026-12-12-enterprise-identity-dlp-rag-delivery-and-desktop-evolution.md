# ADR: Enterprise Identity Federation, Passkeys, Content DLP/Antivirus, ACL-Isolated RAG AI, Cloud-Native Delivery, and Desktop Client Evolution

Status: implemented

## Problem

After delivering core workspace collaboration, heterogeneous storage topology, Office read-only preview, and the initial Windows desktop sync client, 14 enterprise and cross-client roadmap capabilities remained across `backend/`, `console/`, `web/`, `desktop-win/`, and `deploy/`:

1. **Identity Federation, Passwordless Auth & Service Accounts**: Organizations lacked OIDC, SAML 2.0, LDAP/AD, and SCIM 2.0 directory sync (with automatic offboarding cascades across sessions, PATs, and desktop sync clients), WebAuthn/Passkeys passwordless and Step-Up authentication, domain-bounded external guests, and OAuth 2.0 `client_credentials` service accounts.
2. **Content-Level DLP & Upload Antivirus Gates**: `domains/storage/blobs` had no passive ingestion hook or quarantine state to inspect uploaded text/Office payloads for sensitive PII/secrets or scan binaries via ClamAV/ICAP before activation.
3. **ACL-Isolated Semantic Search & RAG AI**: Teams lacked optional hybrid semantic retrieval, cited RAG question-answering, document summarization, and tag suggestions guaranteed never to leak unauthorized documents or bypass `outboundhttp.safe-client@1`.
4. **Production Cloud-Native Delivery & CLI**: Container packaging covered only `cmd/server` and root Nginx frontends; `realtime-gateway`, `async-worker`, `data-maintenance`, `system-updater`, Compose profiles, Kubernetes Helm charts, reverse-proxy templates, multi-arch GHCR OCI publishing, and an official `kanri-cli` were missing.
5. **Console, Web & Desktop Capability Parity**: `console/` lacked dedicated administration screens for Identity Federation/Registration/Memorialize, Content DLP/Antivirus Quarantine, and AI Engine management; `web/` lacked full mobile a11y/TOC polish, PWA install with policy-compliant offline read-only cache, an external KB import wizard, and SSO/Passkey/AI UIs; `desktop-win/` lacked Files On-Demand (`cldapi.dll` hydration), multi-account concurrent profiles, and Windows Hello biometric unlock.

## Decision

1. **Zero-Cross-Leaf Backend Extensions & Contracts (`backend/`)**:
   - **Identity Federation & Passkeys**: Added passive internal contracts `accounts.provisioning@1`, `teams.directory-sync@1`, `pats.revoker@1`, `sync.offboard-wiper@1`, and `sessionguard.service-token-resolver@1`. Implemented `domains/identity/federation` (38 routes covering OIDC via `coreos/go-oidc/v3`, SAML 2.0 via `russellhaering/gosaml2`, LDAP/AD via `go-ldap/ldap/v3`, SCIM 2.0, controlled external guests, and OAuth 2.0 service accounts with provider presets for Feishu, DingTalk, WeCom, Okta, Entra ID, Keycloak, and Google Workspace) and `domains/identity/passkeys` (8 routes using `go-webauthn/webauthn` wired into `dlp.evaluator@1` for Step-Up grants).
   - **Content DLP & Antivirus Quarantine**: Added passive `blobs.ingestion-gates@1`, `quarantined` blob lifecycle status (fail-closed in preview and download streams), and `blobs.quarantine@1` in `domains/storage/blobs`. Extended `domains/access/dlp` with 14 hot-reloaded `contentScan*` / `av*` settings, pure-Go text/Office XML PII & secrets detection (including GB 11643 ID checksum and Luhn validation), ClamAV `INSTREAM` + ICAP `RESPMOD` scanning, and 5 admin quarantine/event/probe routes.
   - **ACL-Isolated Hybrid Search & RAG AI**: Implemented `domains/ai/assistant` (disabled by default for zero-dependency cold boot) with pure-Go HNSW vector indexing (`fogfish/hnsw`), optional external Qdrant adapter, OpenAI/Ollama/vLLM client forced through `outboundhttp.safe-client@1`, real-time fail-closed `acl.evaluator@1.EvaluateBatch` (`browse` + `preview`) filtering on every candidate, outbound PII scrubbing, space allowlists, daily quotas, and 7 user/admin routes.
   - **Dynamic Site Config Projection**: Extended `domains/site/runtimeconfig` (`GET /api/v1/site/config`) to project public `auth`, `ai`, and 5 new `sync.clients` desktop governance settings (`allowOnDemandHydration`, `defaultHydrationMode`, `allowMultiAccount`, `allowWindowsHelloUnlock`, `windowsHelloCacheMinutes`), updated `surface-lock.json` (515 routes, 32 storage descriptors, 43 config units), and regenerated OpenAPI TypeScript schemas.

2. **Cloud-Native Delivery & Official CLI (`cli/`, `deploy/`, `backend/tools/deploygen/`, `.github/workflows/`)**:
   - Delivered `cli/` (`kanri-cli` via `spf13/cobra`) supporting PAT and OAuth 2.0 `client_credentials` authentication, CAS-deduplicated CI publishing, KB archive import, health checks, and AI reindex triggers.
   - Replaced legacy shell packaging scripts with pure-Go `desktop-win/cmd/kanri-pack/`.
   - Extended `deploygen` to emit Dockerfiles and installers for all 5 backend executables (`server`, `realtime-gateway`, `async-worker`, `data-maintenance`, `system-updater`) plus unprivileged Nginx `web`/`console` images with Docker `HEALTHCHECK`.
   - Added production `deploy/compose/` (with optional `postgres`, `redis`, `meilisearch`, `gotenberg`, `clamav`, `ollama`, and `qdrant` profiles), Kubernetes Helm chart (`deploy/helm/kanri/`), Nginx/Caddy/Traefik reverse-proxy templates (`deploy/proxy/`), and GHCR multi-arch (`linux/amd64`, `linux/arm64`) OCI publishing + `localrelease -audit` / `-publish-feed` in `.github/workflows/release.yml`.

3. **Admin Console & Web Workspace UIs (`console/`, `web/`)**:
   - `console/` added `/identity` (SSO/IdP wizard, directory sync & SCIM tokens, guests, service accounts, registration policy & entrance quiz), user memorialization controls in `/users`, Content DLP & Antivirus Quarantine tabs in `/dlp`, and `/ai` engine administration with 5-locale parity (2,120 keys).
   - `web/` added mobile/tablet responsive `<1280px` TOC drawer, `100dvh` editor height, Skip-to-main navigation, keyboard-accessible folder/share rows, localized `aria-label`/`htmlFor` coverage, `vite-plugin-pwa` unified Service Worker (`src/sw.ts`, `NetworkOnly` for `/api/`, merged Web Push) with policy-compliant IndexedDB offline read-only cache (refusing watermarked/preview-only/non-downloadable docs and clearing on logout), External KB Import Wizard, AI Knowledge Assistant drawer + in-editor AI actions, and SSO/LDAP/Passkey login & Step-Up UIs with 5-locale parity (1,313 keys).

4. **Windows Desktop Client Evolution (`desktop-win/`)**:
   - Added dynamic `cldapi.dll` Files On-Demand (`CfRegisterSyncRoot` progressive mode, `CfConnectSyncRoot` + `CF_CALLBACK_TYPE_FETCH_DATA` via `syscall.NewCallback`, `CfExecute` `TRANSFER_DATA`, placeholder creation, and explicit Hydrate/Dehydrate batch controls).
   - Added `internal/profiles/` multi-account concurrent coordinator (`profiles.json`, legacy single-account migration, per-profile SQLite/Credential Manager isolation via `credstore.NewPrefixed`, and aggregated cross-profile tray badges).
   - Added `credui.dll` (`CredUIPromptForWindowsCredentialsW`) Windows Hello biometric/PIN verification with server-clamped TTL cache and lock/unlock UI across all 5 desktop locales (154 keys).

## Alternatives considered

- **Cross-Leaf Direct Imports for Offboarding, DLP Scanning, or AI ACL Checks**: Rejected because it violates Kanri's four-quadrant dependency boundary and breaks independent domain removability (`tests/arch`). Passive contract slots (`blobs.ingestion-gates@1`, `accounts.provisioning@1`, `teams.directory-sync@1`, `pats.revoker@1`, `sync.offboard-wiper@1`, `acl.evaluator@1`) preserve zero cross-leaf coupling.
- **Caching API Responses or Watermarked Documents in the PWA Service Worker**: Rejected to prevent DLP leakage on shared devices. The Service Worker uses `NetworkOnly` for `/api/*`, and the IndexedDB offline read-only cache strictly blocks watermarked, `preview_only`, and non-downloadable nodes while purging itself on logout.
- **Requiring External Vector Databases (Qdrant/Milvus) for AI Search Cold Boot**: Rejected so single-binary zero-dependency cold startup remains intact. Pure-Go `fogfish/hnsw` works out of the box when enabled, with Qdrant available as a hot-configurable external driver.
- **CGO Bindings for Windows `cldapi.dll` / `credui.dll` or Python/Shell Packaging Scripts**: Rejected to preserve `CGO_ENABLED=0` reproducible builds and zero script sprawl; dynamic `syscall.NewLazyDLL` calls and `cmd/kanri-pack` keep the entire Windows client pure Go.

## Consequences

- **Benefits**: All 14 remaining roadmap capabilities across Backend, Console, Web, Desktop-Win, CLI, and Cloud-Native Deployment are delivered end to end with dynamic Admin Console governance, permissive-only third-party OSS dependencies, 5-locale parity, and zero cross-leaf coupling.
- **Operational Notes**: Optional external integrations (OIDC/SAML/LDAP IdPs, ClamAV/ICAP scanners, Qdrant, Ollama/vLLM/OpenAI, and optional Compose services) stay disabled by default until configured by administrators in Console (`/identity`, `/dlp`, `/ai`, `/system`).
- **Enforcing Guards**: Verified via backend `arch-static`, `surface-check`, domain/catalog/deploygen Go tests, and `doccheck`; `cli/` Go tests & build; `console/` `api:check`, `lint`, `test:i18n`, Chromium Vitest, and `build`; `web/` `site-config:check`, `api:check`, `lint`, `test:i18n`, Vitest, and PWA `build`; and `desktop-win/` `CGO_ENABLED=0 go test ./...`, `kanri-pack` smoke build, and frontend `lint`, `test:i18n`, Vitest, and `build`.
