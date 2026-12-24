# 0047. `orphanReferrers`

- Status: accepted
- Date: 2026-12-24
- Deciders: owner (v1 rule catalog, ADR 0008: `orphanReferrers` off by default); implementer
  (mechanics)
- Related: ADR 0003, 0008, 0043; extended by ADR 0048 (protection, cascade, listing)

## Context

ADR 0008 put `orphanReferrers` in the v1 catalog: signatures, SBOMs and attestations whose
subject no longer exists. It was not implemented with the other rules. Referrers are artifacts,
out of scope by default (ADR 0003), so a rule for them must not open them to every other rule.

## Decision

1. `delete: {orphanReferrers: true}` is a selector criterion, valid only inside `delete` (a
   bound for the "delete everything" checks).
2. A referrer's subject is its OCI `subject`, or the digest named by cosign's tag scheme
   (`sha256-<hex>.sig`, `.att`, `.sbom`) when every tag of the manifest follows it
   (`core.Manifest.Referent`).
3. It is an orphan when that digest is not among **all** the repository's manifests, evaluated
   or not.
4. Referrers that are out of scope enter the evaluation only when a rule uses `orphanReferrers`,
   and then only those rules see them; one they do not select stays protected
   (`artifactType`). Referrers already in scope through `artifactTypes` are evaluated by every
   rule, as before.
5. Protections and safeguards apply as for anything else.

## Consequences

- What can be found depends on the listing: ECR, GHCR, DigitalOcean and GAR list referrers with
  their subject; the generic OCI adapter sees cosign's tag scheme; Docker Hub and Harbor list
  neither. Harbor and ACR delete referrers with their subject anyway.
- `examples/use-cases/orphan-referrers.yaml` shows the rule next to an age rule.
