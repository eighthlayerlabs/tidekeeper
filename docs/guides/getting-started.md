# Getting started

Four commands, in the order you will use them. None of them deletes anything; deleting is
[`apply`](apply.md), and it needs two keys.

| Command | Network | What it answers |
|---|---|---|
| `validate` | none | Is the configuration well formed and sane? |
| `explain` | none | Which value does each setting take, and where does it come from? |
| `preflight` | registries, clusters | Can tidekeeper reach and read everything it needs? |
| `plan` | registries, clusters | What would be deleted, kept or protected, and why? |

![Two configuration files pass the validation gates; one stops at the schema with exit 20](../assets/illustrations/validate.gif)

## validate: read the chart before sailing

`validate` runs phases 1-5 offline: input, schema, semantics, credentials and run coherence.
Errors name the exact path in the file. Rules that could delete without any bound (every image
with some tags, everything older than nothing) are refused unless you opt in explicitly.

![validate catches a typo and refuses a rule that would delete every stable image](../assets/demos/validate.gif)

Exit codes: 0 valid (warnings allowed), 10 input, 20 schema, 30 semantics, 40 credentials,
50 coherence.

## explain: the logbook

`explain` prints every effective setting of a registry or repository with its origin: the
binary's defaults, the file's `defaults`, the registry, a repository override or the
environment. `TIDEKEEPER_SAFEGUARDS_*` variables can only make safeguards stricter: a looser
value is ignored, and the origin shows which one won.

![explain shows every setting and its origin; the environment tightens minKeep and cannot loosen minAge](../assets/demos/explain.gif)

With `--inventory-file` and `--digest`, `explain` also narrates the decision for one manifest.

## preflight and plan

`preflight` adds phase 6: network, TLS, credentials, repository existence, delete permission
where it can be verified, each consumer cluster, snapshot freshness and clock skew. `plan` runs
the same checks, then lists every manifest with its decision and reason. Try both against a
throwaway local registry:

```sh
make dev-image registry-up run-local   # seeds demo images, prints the plan
make preflight
```

The [README](../../README.md#quick-start-plan-mode) shows a plan protecting an old image that
production still runs. Next: [applying a plan](apply.md) and
[cluster access](cluster-access.md).
