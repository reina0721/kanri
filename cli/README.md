# Kanri CLI

Command-line client for Kanri knowledge base automation, CI/CD document publishing, external archive imports, and operational maintenance.

## Authentication

Authenticate with a Personal Access Token (PAT) or an OAuth 2.0 Service Account (`client_credentials`):

```sh
kanri-cli auth login --server https://kb.example.com --token kr_pat_...
kanri-cli auth login --server https://kb.example.com --client-id sa_... --client-secret kr_sec_...
```

Environment variables (`KANRI_SERVER`, `KANRI_TOKEN`, `KANRI_CLIENT_ID`, `KANRI_CLIENT_SECRET`) override saved configuration for stateless CI/CD pipelines.

## Commands

| Command | Purpose |
| :--- | :--- |
| `kanri-cli auth login \| status \| logout` | Store, inspect, or clear credentials |
| `kanri-cli spaces list` | List accessible knowledge spaces |
| `kanri-cli publish --space <id> --dir <dir> [--prefix <path>] [--dry-run]` | Publish local files using SHA-256 CAS deduplication and atomic sync commit |
| `kanri-cli import --space <id> --format <notion\|confluence\|yuque\|obsidian\|markdown_zip> --file <zip>` | Upload and trigger an asynchronous knowledge base import |
| `kanri-cli maintenance health \| ai-reindex` | Verify server health or trigger AI vector reindexing |
| `kanri-cli version` | Print stamped binary version metadata |

Pass `--json` to any command for structured machine-readable output.

## Build and Test

```sh
cd cli
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o kanri-cli ./cmd/kanri-cli
```
