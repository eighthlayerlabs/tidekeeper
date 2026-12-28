# Owner checklist

What only the owner can do, collected from the grilling (`docs/grilling-log.md`, "Owner action
items") and from the phases since. Everything else is automated in the repository.

## Before the first release (v0.1.0)

- [ ] Settings → Actions → General → Workflow permissions: allow GitHub Actions to create and
      approve pull requests. release-please needs it to open the release PR; until then the
      `release` workflow's first job fails on every push to `main`.
- [ ] Merge the release PR that release-please opens on `main`. It tags `v0.1.0`, and the
      `release` workflow builds, signs and publishes the assets, images (`ghcr.io`) and chart.
- [ ] After the first publish, make the `ghcr.io` packages public
      (`tidekeeper-*`, `charts/tidekeeper`): GitHub creates them private.
- [ ] Check the release with the commands in [Operating tidekeeper](operations.md), "Verifying
      a release".
- [ ] Remove `"release-as": "0.1.0"` from `release-please-config.json` (it pins the first
      version only); otherwise every later release PR proposes 0.1.0 again.

## Before v1.0 (release gate, `docs/status.md`)

- [ ] Validate each cloud adapter in a sandbox account, with explicit permission per provider
      and per phase: read-only first (record and sanitize fixtures, answer the open questions
      in `docs/providers/<provider>.md` §10), then deletions limited to the sandbox. Each one
      loses the "experimental" label in the README when it passes: ACR, ECR, GAR, GHCR,
      Docker Hub, DigitalOcean, OVHcloud MPR. Also workload identity towards a remote EKS, GKE
      and AKS cluster (ADR 0050).
- [ ] Keep sandbox credentials outside the repository (for example
      `~/.config/tidekeeper/sandbox.env`, mode 600).

## Accounts (the owner said "wait")

- [ ] GitHub Sponsors profile and Buy Me a Coffee (`.github/FUNDING.yml` is ready).
- [ ] Artifact Hub: register the chart repository after the first chart release (the README
      badge already points to it).
- [ ] Codecov, if the coverage badge should show a number: the README badge expects it; CI
      computes coverage without it.
- [ ] Optional: a domain for the documentation; a Docker Hub mirror namespace.

## Repository settings (done on 2026-12-22, keep them)

- [x] Branch protection on `main` with the required checks, DCO, secret scanning with push
      protection, private vulnerability reporting.
