# PROVIDER_NAME

> Research status: <complete | partial>. Consulted: 2026-12-17.
> Every factual statement links to official documentation. Statements that could not be
> confirmed from an official source are marked **UNVERIFIED** and must not drive
> implementation until confirmed.

## Summary

| Topic | Answer | Source |
|---|---|---|
| Recommended client approach | e.g. SDK for identity only + Distribution API over net/http | |
| Delete granularity | by digest / by tag / untag supported? | |
| Space reclaimed | immediately / after provider GC | |
| Last pull date exposed | yes/no (field) | |
| Delete permission verifiable without side effects (D13) | yes/partial/no + API | |
| Native soft delete / restore | yes/no + window | |
| Preferred auth type | | |

## 1. Go SDK and no-SDK alternative

- Official/recommended SDK: module path, latest version, GA/beta, approximate transitive
  module count (measured or from go.mod), what it would be used for.
- No-SDK alternative: what can be done with the OCI Distribution API or the provider REST API
  over net/http; cost (auth flow, request signing, maintenance).
- Recommendation (fewest dependencies that is still safe and maintainable). Security-sensitive
  parts (request signing, identity flows, token exchange) always use the official library.

## 2. Naming and structure

Registry / account / project / region / repository / image naming; endpoint format; how a
repository must be declared in tidekeeper config and validated (regex or rules), with examples
using fictitious values only.

## 3. Listing

Repositories, tags, digests, created / last updated / last pulled dates, sizes (manifest vs
layers, index handling), pagination mechanism and limits, multi-arch indexes and untagged
manifests visibility.

## 4. Deletion

Delete by digest, delete by tag, untag (remove a tag without deleting the manifest), index
deletion semantics (children), referrers/signatures behaviour, immediate vs GC space reclaim,
immutable tags / locks (how they surface: error code), idempotency (status code when the
object is already gone).

## 5. Rate limits and errors

Documented limits, 429 / Retry-After behaviour, throttling headers, relevant error codes.

## 6. Native lifecycle / retention policies

What exists, how it coexists with tidekeeper (risks of double management, recommendations).

## 7. Delete permission verification (D13)

Whether it can be checked without side effects, and with which API; required permission for
the check itself.

## 8. Authentication

For each auth type: name in tidekeeper (`oidc | managed-identity | workload-identity |
static-token | basic | key-file | docker-config | client-cert | ...`), how it works,
preferred / supported / discouraged (blocked unless explicit exception), minimum permissions
(exact role or policy for list + delete, and read-only for plan), Kubernetes ServiceAccount
annotations/labels if any, and source.

## 9. Soft delete and recovery

Native restore/soft-delete features and windows; what a recovery from tidekeeper's recovery
record (original manifest JSON + tags) would require on this provider.

## 10. Open questions

Anything not confirmed, with what would confirm it.

## Sources

Numbered list of every URL used, with consultation date.
