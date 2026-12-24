# 0048. Referrers follow their subject

- Status: accepted
- Date: 2026-12-24
- Deciders: owner ("do everything you propose", 2026-12-24); implementer (mechanics)
- Related: ADR 0003, 0008, 0009, 0047

## Context

ADR 0047 left three gaps:

- `docs/design.md` promised that kept subjects protect their referrers, but nothing did. With a
  signature type in `artifactTypes` and an age rule, the signature of an image in use could be
  deleted, and an admission policy that requires it would then refuse the next deployment.
- `orphanReferrers` only saw referrers whose subject was already gone. Deleting an image left
  its signatures and SBOMs behind, and once untagged referrers lose their subject nothing can
  find them again: the referrers API is asked by subject digest.
- The generic OCI adapter and Docker Hub did not list referrers without a tag.

## Decision

1. **A kept subject protects its referrers.** `protectChildren` keeps a referrer whose subject
   is not deleted (reason `protection`/`subject`), whatever selected it, until nothing
   changes, like index children.
2. **Cascade.** With an `orphanReferrers` rule, a referrer whose subject this plan deletes is an
   orphan too: orphan rules see the manifests that survive the rules, repeated until stable (a
   signature of an SBOM of a deleted image). In-scope referrers (`artifactTypes`) are evaluated
   again by every rule against the survivors, so a keep vote still wins. If a protection or a
   safeguard keeps the subject afterwards, item 1 keeps the referrer. Without an orphan rule
   nothing cascades (orphanReferrers is off by default, ADR 0008).
3. **Apply.** A referrer's delete carries its `subject`. It runs after every other deletion,
   and only once the subject is gone (`ManifestExists`, part of `providers.TagResolver`): a
   subject still present skips it as `skipped-changed`; a subject that cannot be checked fails
   it.
4. **Listing.** The generic OCI adapter asks for the referrers of every listed manifest
   (`DiscoverReferrers`): the referrers API, or the `sha256-<digest>` tag schema where the
   registry lacks it. Docker Hub uses the API only and builds referrers from its descriptors,
   because a manifest GET (the tag-schema fallback, or fetching the referrer) counts as a pull:
   dates come from the `org.opencontainers.image.created` annotation, otherwise they are unknown
   and `minAge` keeps the referrer. A discovery failure only leaves referrers unlisted, which
   is safe, and is logged. GHCR, DigitalOcean, GAR, ECR and ACR already list every manifest;
   Harbor and ACR delete referrers with their subject.

## Consequences

- One more request per listed manifest on generic OCI registries (two levels for referrers of
  referrers). It is bounded by the adapter's concurrency.
- Superseded referrers of a kept image (an old signature after re-signing) are never deleted.
  Pruning them would need an explicit opt-in.
- Whether Docker Hub has the referrers API, and whether that call counts as a pull, is
  unverified (`docs/providers/dockerhub.md` §3): without it, a warning, and nothing changes.
- Diagram: `docs/assets/illustrations/referrers.gif`.
