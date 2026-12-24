---
name: tidekeeper-rules
description: Translate what someone wants to keep or remove from a container registry ("keep the last 10", "never touch releases", "delete untagged after a week") into tidekeeper rules and safeguards, and explain how keep and delete rules combine. Use when writing or reviewing tidekeeper retention rules.
---

# Turn retention intent into tidekeeper rules

Reference: `docs/guides/concepts.md` (how rules, keep-wins, safeguards and usage protection
work), `docs/guides/init.md` (answer-file `keep` and `delete`) and `examples/use-cases/`
(one file per common case).

## Questions

1. **What may go?** An age (older than N days), not pulled for N days (only where the provider
   records pulls: ACR has no pull dates; ECR, Docker Hub and Harbor do), or untagged images.
   There must be at least one delete criterion; tidekeeper never deletes without one.
2. **What must stay regardless?** The N newest per repository, exact tags (`latest`, `stable`),
   tag prefixes (`release-`), or the N newest semantic versions per major. Keep always wins over
   delete.
3. **How careful?** Minimum age, minimum images kept per repository, the largest share of a
   repository one run may delete. Images in use in the declared clusters are never deleted,
   whatever the rules say.

## Output

- For the assistant: the `keep` and `delete` blocks of an answer file.
- For anything the answer file cannot express (streams, size quotas, duplicates, regexes,
  platforms): rules written by hand in the configuration, starting from the closest file in
  `examples/use-cases/`, then `tidekeeper validate` and `tidekeeper explain` to show which rule
  decides each image.

Always end with `plan --output-format table`, which deletes nothing, and read the result with
the user.
