# 0036. Preflight (phase 6): registries, clusters and usage sources

- Status: accepted
- Date: 2026-12-22
- Deciders: implementer (F6; spec 5.9 phase 6, ADR 0013, 0016, 0017)
- Related: ADR 0010, 0033, 0035

## Context

Spec 5.9 phase 6 checks, with network access and without deleting anything: DNS, TCP, TLS,
valid credentials, repository listing, existence of every declared repository, delete
permission when verifiable without side effects, consumer clusters, external usage sources
and clock skew. A failure blocks apply for the affected registry only.

## Decision

1. `internal/preflight` checks each selected registry in order: adapter construction, DNS, TCP,
   TLS handshake with the adapter's own TLS settings (plain HTTP is a warning), authenticated
   `GET /v2/`, clock skew against the registry `Date` header (> 5 minutes fails, missing header
   warns), repositories, delete permission. A failed network or credential step stops the
   remaining checks for that registry; its listing is skipped by `plan`.
2. Repositories: every `discovery.repositories` entry must exist (`GET /v2/<name>/tags/list?n=1`);
   a missing one fails by default, or warns with `preflight.missingRepositories: warn`. Without
   a list, the catalog must be listable.
3. Delete permission (ADR 0013) on up to 10 repositories: the adapter asks oras-go for a token
   with `repository:<name>:pull,delete` through a `HEAD` of a digest that cannot exist, records
   the token through a wrapping cache and reads the JWT `access` claim (unverified decoding,
   used only for this check). Granted → ok. Denied → fail when both apply keys are present,
   warn otherwise (read-only identities are expected for plan). Not verifiable (anonymous,
   Basic, mTLS, opaque tokens) → warn, or fail with `preflight.requireVerifiedDeletePermission`.
   The check never sends a mutating request; the opt-in `DELETE` probe of
   `providers/oci.md` §7 is not implemented.
4. Results are validation phase 6 in the same report as phases 1-5 (`preflight` subcommand;
   exit 0 / 60 all failed / 80 some failed). `plan` runs phase 6 before listing and records
   every failure in `apply.blockedBy`; apply requires both keys **and** no blockers.
5. A plan from `--inventory-file` is offline: phase 6 cannot run, so every registry carries the
   blocker "preflight not run" and can never be applied.
6. Adapters opt in through `providers.Prober`; an adapter without it fails phase 6 (fail-closed).
7. Clusters (F6b): every allowlisted cluster used by the selected registries is checked once
   with the minimal client of ADR 0005 (`internal/kube`, standard library only): client
   configuration, DNS, TCP, TLS with the cluster CA, `GET /version`, clock skew, and
   SelfSubjectAccessReview for `get`/`list` on each collector resource; an identity that can
   list Secrets gets a warning. A failed cluster fails phase 6 for every registry reading usage
   from it, unless `acknowledgeUnmonitoredClusters` turns it into a warning. Supported cluster
   authentication: in-cluster ServiceAccount, `token`, `client-cert`, `kubeconfig` with embedded
   credentials (exec plugins, auth providers and `insecure-skip-tls-verify` refused; the server
   must equal the allowlisted endpoint). `workload-identity` fails closed until F7.
8. Snapshot and external usage sources must be readable and fresher than `maxAge`.

## Consequences

- Against `registry:3` (anonymous, plain HTTP) phase 6 passes with warnings: no TLS, delete
  permission not verifiable.
- Verified against kind (`make kind-up test-usage`): the collector role passes, an identity
  without permissions blocks apply, the admin kubeconfig passes with the Secrets warning, an
  untrusted CA fails TLS.
- `--skip-preflight` (spec 5.9, dev mode only) is not implemented yet.

## Alternatives considered

- Rebuilding oras-go's token cache key to read the token: depends on how oras-go merges
  challenge scopes; the wrapping cache does not.
- Requesting tokens with a hand-written token client: duplicates security-sensitive code that
  oras-go already hardens (P16).
