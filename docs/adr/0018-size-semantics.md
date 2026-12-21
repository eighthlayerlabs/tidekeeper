# 0018. Size semantics and units

- Status: accepted
- Date: 2026-12-17
- Deciders: implementer (spec D18)

## Decision

1. `sizeBytes` of a manifest is the size reported by the provider for that image (documented per
   provider in `docs/providers/*.md`; usually compressed config + layers). Generic OCI: sum of
   `config.size` + `layers[].size` from the manifest.
2. Index (multi-arch): sum of its children's sizes, flagged `sizeIsUpperBound: true` because
   layers may be shared.
3. Space-to-reclaim estimates count each layer digest once and exclude layers referenced by any
   kept manifest when layer digests are available; otherwise they are labelled upper bounds. The
   report states whether the provider needs garbage collection.
4. Config units are explicit and case-sensitive: `B`, `KB`, `MB`, `GB`, `TB` (powers of 1000) and
   `KiB`, `MiB`, `GiB`, `TiB` (powers of 1024). Bare numbers are rejected.
5. Legacy aliases (`largerThanMB`, `smallerThanMB`, `save_large_than`, …) keep the semantics of
   the previous attempts, which computed "MB" as bytes / 1024 / 1024 (rr/acr.py, go/…
   acr_inventory.go): they are MiB.
