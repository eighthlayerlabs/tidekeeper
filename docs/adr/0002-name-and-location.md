# 0002. Project name, repository and naming conventions

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D1)

## Decision

| Item | Value |
|---|---|
| Project | `tidekeeper` |
| Repository / Go module | `github.com/eighthlayerlabs/tidekeeper` |
| Binaries | `tidekeeper-<provider>` and all-in-one `tidekeeper` |
| Images | `ghcr.io/eighthlayerlabs/tidekeeper-<provider>`, `ghcr.io/eighthlayerlabs/tidekeeper` |
| Second apply key | `--apply` / `TIDEKEEPER_APPLY=true` |
| Environment prefix | `TIDEKEEPER_` (non-secret values only) |
| Chart | `tidekeeper` |
| Documentation language | English |

Availability was checked on 2026-12-17 (GitHub org and Docker Hub namespace free; Go proxy
unknown module). Unrelated name clash: a TIDAL music downloader repository also called
tidekeeper.

## Consequences

The module path is tied to the GitHub organization; moving it later breaks imports. A vanity
domain must be decided before the first release if wanted.
