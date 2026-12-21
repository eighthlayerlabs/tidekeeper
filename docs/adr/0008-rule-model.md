# 0008. Rule model: independent votes merged conservatively

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D7); implementer (incompatibility analysis)
- Related: spec 5.7

## Decision

1. Unit of decision: a manifest digest in a repository (with its tags).
2. Pipeline per repository: scope (artifact type, include/exclude) → every rule votes
   `keep | delete | no-opinion` per digest over the **full** set → merge → hard protections
   → safeguards → plan.
3. Merge: any keep → keep; else any delete → delete; else keep. Rule order is irrelevant.
4. Count rules (`keepLast`, `keepOldest`, `semverKeep`, `keepLastPerStream`, `sizeQuota`…)
   count over the total or their own selector, never over another rule's survivors.
5. Hard protections can only save (in use, protected references/digests, protected tags,
   immutable tags, children of kept indexes, referrers of kept subjects, tidekeeper's own image).
   Safeguards can only stop deletions.
6. Every decision carries its winning reason; `explain` and the report also list losing votes.
7. v1 catalog: legacy 34 strategies as aliases (both `large_than` and `larger_than`
   spellings), plus `untagged`, `notPulledSinceDays`, `semverKeep`, `keepLastPerStream`,
   `protectedTags`, `sizeQuota`, `orphanReferrers` (off by default), annotation and platform
   filters. Rules needing data a provider lacks are rejected by `validate`.
8. Date boundaries are exclusive (parity with the go/ tests). Invalid regex or missing
   parameters are validation errors.
9. Incompatibility analysis:
   - static (validation phase 3): exact/prefix/suffix overlaps between keep and delete, delete
     rules fully vetoed (dead), keep-all making deletes dead, `protectedTags` vs explicit delete
     lists (error);
   - dynamic (plan): rules that never won, rules vetoed everywhere — regex overlap is not
     statically decidable in general;
   - chart: same static checks in `_validate.tpl` (errors via `fail`, warnings in `NOTES.txt`),
     kept in parity with Go through shared fixtures (ADR 0026).
10. New subcommand `inventory`: lists repositories, tags, digests, sizes, dates and usage
    without evaluating rules.

## Clarifications from F2 (implementer, 2026-12-21)

- Tag criteria: a `keep` rule matches a manifest when **any** of its tags matches. A `delete`
  rule votes a full delete only when **every** tag matches; otherwise the matching tags become
  untag candidates, applied only with `untagSurplusTags: true`. A rule that did not select all
  tags of a shared digest can therefore never delete it.
- A keep rule's explicitly matched tags are never untagged.
- `notPulledSinceDays` never matches a manifest with an unknown last-pull time.
- `tagRegex` uses RE2 search semantics (unanchored); anchor with `^…$`. Legacy strategy
  parameters given as a **list** (as rr/ accepted) mean "any of"; regex lists emulate Python's
  `re.match` (anchored at the start).
- Legacy `save_*` strategies expand to `[keep: X, delete: {all: true}]` and therefore need
  `allowDeleteAll`; delete rules bounded only by tag names need `allowDeleteAllByTags`.
- `save_<x>_duplicates` keeps the x tag; `delete_<x>_duplicates` removes the x tags and keeps
  the opposite one.
- Parity with the previous attempts is pinned by tests: all go/ cases adapted, and 45 of 72 rr/
  cases identical with 27 categorized deviations in `test/fixtures/legacy/rr_deviations.json`.
