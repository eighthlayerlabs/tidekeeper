# tidekeeper plan

- Plan: `sha256:e1da8393336683eb3c5429be36e371f3c046bc2467fef0d41647c81cc6edb7fb`
- Provider: `oci`
- Reference time: `2026-12-17T12:00:00Z`
- Totals: blocked-in-use=1 delete=3 keep=2 protected=5 skipped-safeguard=1 untag=1

## Registry `main`

- Endpoint: `registry.example.com`
- Status: **ok**
- Apply authorized: false
  - missing key: deployment: --apply / TIDEKEEPER_APPLY=true not set
  - blocked by: preflight not run: offline plan from --inventory-file
- Warning `rule-always-overruled`: rule dangling matched images in repository apps/web but another rule or protection always decided
- Warning `rule-matched-nothing`: rule versions matched no image in repository base/runtime
- Warning `rule-always-overruled`: rule dangling matched images in repository base/runtime but another rule or protection always decided
- Warning `rule-matched-nothing`: rule dedupe matched no image in repository base/runtime

| Repository | Digest | Tags | Decision | Reason |
|---|---|---|---|---|
| `apps/web` | `sha256:a008` | &lt;untagged&gt; | skipped-safeguard | safeguard:minAge — younger than 3d |
| `apps/web` | `sha256:a007` | main-41,main-42 (remove: main-41) | untag | rule:dedupe |
| `apps/web` | `sha256:a005` | prod-2026-10 | protected | protection:protectedTags |
| `apps/web` | `sha256:a004` | feature-x | delete | rule:old |
| `apps/web` | `sha256:a006` | release-7 | blocked-in-use | usage:in-use (prod-eu/web/deployment web) |
| `apps/web` | `sha256:a001` | v1.0.0 | delete | rule:old |
| `base/runtime` | `sha256:b001` | stable | protected | protection:protectedReferences |
| `base/runtime` | `sha256:b002` | &lt;untagged&gt; | protected | protection:index — child of kept index sha256:b001 |
| `base/runtime` | `sha256:b003` | &lt;untagged&gt; | protected | protection:index — child of kept index sha256:b001 |
| `base/runtime` | `sha256:b004` | &lt;untagged&gt; | delete | rule:old |
| `base/runtime` | `sha256:b005` | chart-1.0.0 | protected | protection:artifactType — non-image artifact; evaluated only when its type is listed in artifactTypes |

## Registry `mirror`

- Endpoint: `mirror.example.com`
- Status: **failed**
- Apply authorized: false
- inventory: no inventory available for this registry
  - blocked by: preflight not run: offline plan from --inventory-file

| Repository | Digest | Tags | Decision | Reason |
|---|---|---|---|---|

## Warnings

- `rollback-history-unprotected`: deployment history outside the live cluster state (e.g. Helm revisions) is not a usage source unless helmReleases is enabled; rollbacks to older revisions may need deleted images
- `undeclared-usage-unprotected`: images used outside the declared usage sources (VMs, serverless, CI, laptops) are not protected

> tidekeeper is provided "AS IS", without warranties or conditions of any kind (Apache License 2.0, sections 7 and 8). Always review a plan before applying it.
