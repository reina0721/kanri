# Local Multi-Architecture Release and Supply-Chain Audit (`tools/localrelease`)

[← Executables Overview](../../cmd/README.md) · [Backend Architecture Overview](../../docs/architecture/overview.md)

`localrelease` enumerates every executable under `backend/cmd/`, verifies each entrypoint imports a single generated catalog (`extensions/catalog/<profile>`), compiles static `CGO_ENABLED=0` cross-platform binaries, and executes offline vulnerability call-graph scanning, CycloneDX SBOM generation, and third-party license detection. [Main Pipeline](main.go) · [Input Closure Hash](inputs.go)

## Commands

Run inside `backend/` (targets defined in [`Makefile`](../../Makefile) and [`tools/devgo`](../devgo/README.md)):

| Purpose | Command |
| --- | --- |
| Build host, `linux/amd64`, and `linux/arm64` artifacts | `make release` |
| Build current host platform only | `make release-host` |
| Build a specific Linux architecture (`amd64` or `arm64`) | `make release-amd64` |
| Build all artifacts and run vulnerability, SBOM, and license audit | `make release-audit` |
| Re-audit existing built artifacts | `./tools/go run ./tools/localrelease -audit` |
| Generate an offline Ed25519 signing key pair (JSON) | `./tools/go run ./tools/localrelease -keygen` |
| Package and sign `dist/` artifacts into an `Update Feed v1` feed | `./tools/go run ./tools/localrelease -publish-feed -version 1.3.0 -channel stable` |

## Artifacts, Build Isolation, and Audit Scope

1. **Artifact Manifest and Verification**: Each target platform emits five executables under `backend/dist/` (`server` prefixed as `kanri-<os>-<arch>`, plus `realtime-gateway`, `async-worker`, `data-maintenance`, and `system-updater` with platform suffix and `.exe` on Windows) alongside `release-<os>-<arch>.json`. Verify `Binaries[].SHA256` before deployment or rollback.
2. **Source Closure Fingerprint (`SourceSHA256`)**: The manifest records Git `Revision`, `Dirty` state, and hashes (`SourceSHA256`, `ProfileSHA256`, `BindingSHA256`) over all Go/assembly/`embed` files in each binary's compile closure, all three `go.mod` files, `backend/go.sum`, and `profile.json`. Any source change mid-build fails the run.
3. **Deterministic Build Flags**: Each target runs `extcatalog check`, then builds with read-only modules, `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false`, and `-ldflags=-w` (`amd64 v1` and `arm64 v8.0`), stripping DWARF while keeping symbol tables for call-graph vulnerability analysis. [Container Build](../../Dockerfile) · [Local Workspace](../workspace/main.go)
4. **Offline Vulnerability and Symbol Check**: [`audit.go`](audit.go) and [`symbols.go`](symbols.go) run `go mod verify` across all three modules, fetch the public [Go vulnerability database](https://go.dev/security/vuln/) snapshot, scan source call graphs and resolved binary symbols locally, and write `dist/audit/summary.json`.
5. **SBOM and License Detection**: [`licenses.go`](licenses.go) invokes pinned [CycloneDX](https://github.com/CycloneDX/cyclonedx-gomod) for per-binary `*.cdx.json` files and [go-license-detector](https://github.com/go-enry/go-license-detector) to output `licenses.json`.
