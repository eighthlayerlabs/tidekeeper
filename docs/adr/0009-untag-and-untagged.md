# 0009. Duplicates, untag versus delete, untagged manifests

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D8, P10)

## Decision

1. Duplicate rules only untag; they never delete a manifest. If the provider cannot untag,
   the action is skipped with a warning.
2. Optional `untagSurplusTags` (default false): on kept digests, untag tags that received only
   delete votes.
3. `untagged` deletes an untagged manifest only if no kept index references it and it is not in
   use; referrers stay protected by default (ADR 0003).
4. A digest that loses its last tag during a run is not deleted in the same run; `minAge` for
   untagged manifests counts from when the last tag was removed (tracked by provider data where
   available, otherwise by the previous report; unknown → treated as just untagged).
5. Provider research (`docs/providers/README.md`): where untag can become a deletion (removing
   the last tag on ECR; ACR untagged retention policy; Harbor GC on untagged; DigitalOcean
   "untagged manifests" GC; Zot default retention), the planner treats the untag as a delete for
   usage checks and safeguards and warns. tidekeeper never triggers GC modes that delete
   untagged manifests.
