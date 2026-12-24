# 0046. Release pipeline and generated reference documents

- Status: accepted
- Date: 2026-12-24
- Deciders: owner (spec 5.10, F12, ADR 0021, "do everything left without asking", 2026-12-24);
  implementer (mechanics)
- Related: ADR 0004, 0021, 0026, 0028, 0031, 0045

## Context

F12's acceptance: `make docs` regenerates the references without a diff; a reference exists
for every parameter and value; there is a guide for every provider and authType;
`make release-dry-run` produces binaries, checksums, SBOMs and images, the signature verifies
with a test key, and the final images have no critical or high vulnerabilities.

## Decision

1. **Reference documents are generated** by `make docs`:
   - `hack/docgen` writes `docs/reference/config.md` from `schema/config.v1.schema.json`, and
     `docs/reference/cli.md` by running the CLI in process (usage and every subcommand's
     flags as the binary prints them, plus the environment variables).
   - The chart's `values.schema.json` and `README.md` (helm-docs) are regenerated too.
   - CI runs `make docs CHECK=1`, which fails on any difference. Guides per provider and
     authType are hand-written; a wizard test fails if one is missing.
2. **One build script** (`hack/release.sh`) serves the dry run and the release. It builds
   every binary for linux and darwin on amd64 and arm64, as reproducible archives with
   `LICENSE` and `README.md`. It writes an SPDX SBOM per archive (syft), packages the chart at
   the same version, and writes `SHA256SUMS`.
3. **Images contain the released binaries.** `build/Dockerfile.binary` copies
   `<arch>/tidekeeper` onto the same pinned distroless base as `build/Dockerfile`; lint fails
   if the two pins differ. Building from binaries avoids recompiling inside the image and
   needs no BuildKit for one architecture. `build/Dockerfile` stays for source builds and CI's
   image scan.
4. **`make release-dry-run`** signs `SHA256SUMS` with a throwaway cosign key in `tmp/`, verifies
   it, and checks that a tampered file fails verification. It pushes one image per binary for
   the build machine's architecture to the local registry, signs, verifies and scans each
   (`trivy`, no HIGH or CRITICAL). The transparency log is skipped for the test key only.
5. **The release workflow** (`.github/workflows/release.yml`, actions pinned by SHA) runs
   release-please (versions in `Chart.yaml` move with the binaries). When a release is
   created, it:
   - runs `make release`;
   - signs `SHA256SUMS` keylessly with the workflow identity;
   - uploads the assets;
   - builds multi-arch images with buildx from the same binaries, with SBOM and provenance,
     and signs them;
   - pushes the chart to `oci://ghcr.io/<owner>/charts` and signs it;
   - tags the nested Go modules (`providers/<p>/vX.Y.Z`, `allinone/vX.Y.Z`).
6. **Operations and liability:** `docs/operations.md` covers roll-out, day-to-day, recovery per
   provider, upgrades and release verification, and carries the full disclaimer (R3, ADR
   0031). `docs/owner-checklist.md` lists what only the owner can do.

## Consequences

- The release workflow cannot run before the first release PR is merged; its steps are those
  the dry run exercises, except keyless signing, buildx multi-arch and the ghcr.io pushes.
- New ghcr.io packages start private: making them public is an owner action.
