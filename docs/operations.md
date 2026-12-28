# Operating tidekeeper

> tidekeeper is provided "AS IS", without warranties or conditions of any kind (Apache License
> 2.0, sections 7 and 8, the binding text). Neither the project nor its contributors are liable
> for damage caused by misconfiguration, by bugs in tidekeeper, or by failures or behaviour
> changes in provider APIs, libraries or SDKs. Always review a plan before applying it.

## Rolling it out

1. **Configuration.** Write it with `tidekeeper-init` ([guide](guides/init.md)), or start from
   [`examples/`](../examples). `validate` checks it offline.
2. **Credentials.** Follow [`docs/auth/`](auth/README.md) for your provider. Grant the
   read-only set first.
3. **Read-only runs.** `preflight`, then `plan --output-format table`. In Kubernetes, install the
   [chart](../charts/tidekeeper/README.md) with `apply.enabled: false`: every run is a plan in
   the Job logs.
4. **Review.** Look for `delete` decisions you did not expect, `unknown-usage` (a cluster that
   could not be read), and the warnings: native retention policies, unmonitored consumers,
   rollback history.
5. **Turn deletion on per registry.** Set `dryRun: false` on the registries you trust, and
   then `apply.enabled: true` (or `--apply`). Keep the safeguards; lower `minAge` and `minKeep`
   only once plans look right ([applying a plan](guides/apply.md)).

## Day to day

- **Exit codes** ([ADR 0016](adr/0016-exit-codes.md)): alert on anything other than 0, and on
  90 (every registry skipped because a lock was held) if it repeats. 80 means at least one
  registry failed while others succeeded.
- **Metrics** (Deployment mode, `metrics.enabled`): alert when a registry has not run
  successfully for longer than its schedule allows; rules and a dashboard in
  [`examples/monitoring`](../examples/monitoring/README.md) ([ADR 0051](adr/0051-prometheus-metrics.md)).
- **Logs** are JSON on stderr, one event per line, and never contain secrets. The report (plan
  or apply) is JSON on stdout, or the `--output-file`.
- **Changes to the configuration** take effect at the next run. The chart's hook rejects an
  invalid configuration at `helm upgrade`, and the initContainer re-checks it before each run.
- **When do runs happen?**
  `helm template … | tidekeeper explain --schedules - --output-format table`
  ([scheduling](guides/scheduling.md)).
- **Why was an image kept?** The plan's `reason` and `votes`, or `explain --inventory-file …
  --digest …`. The [troubleshooting skill](../skills/tidekeeper-troubleshoot/SKILL.md) walks
  through the common cases.

## Recovery

Deletions cannot be undone by tidekeeper. Each provider differs:

| Provider | After a deletion |
|---|---|
| GHCR | versions can be restored for 30 days |
| ACR, ECR, GAR, Docker Hub | none: final (ECR: archive instead of deleting, if you need reversibility) |
| DigitalOcean, Harbor, generic OCI | re-push the manifest before garbage collection removes its layers |

Keep the plan JSON of every apply. It lists every digest and tag, and lets you re-push from your
build pipeline.

## Upgrades

The binaries, images and chart share one version (ADR 0021). The configuration schema has its
own `version`, which changes only on breaking changes. `validate` with the new binary before
upgrading the chart.

## Verifying a release

Every release asset is listed in `SHA256SUMS`, which is signed with the release workflow's
identity (Sigstore keyless). Images and the chart are signed the same way.

```sh
cosign verify-blob SHA256SUMS --bundle SHA256SUMS.sigstore.json \
  --certificate-identity-regexp '^https://github.com/eighthlayerlabs/tidekeeper/\.github/workflows/release\.yml@' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum -c SHA256SUMS --ignore-missing
cosign verify ghcr.io/eighthlayerlabs/tidekeeper-oci:<version> \
  --certificate-identity-regexp '^https://github.com/eighthlayerlabs/tidekeeper/\.github/workflows/release\.yml@' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

Every archive has an SPDX SBOM next to it (`*.spdx.json`), and every image carries an SBOM and
provenance attestation.

The nested Go modules (`providers/<p>`, `allinone`) are tagged on release commits outside
`main`, so that `go install …@<version>` works for every binary (ADR 0049); the release
workflow installs each one to prove it. `git show providers/acr/<version>` shows that commit.
