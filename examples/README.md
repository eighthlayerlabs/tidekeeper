# Examples

Validate any example with the all-in-one binary (`make validate-config` runs all of them):

```sh
REGISTRY_PASSWORD=dummy REGISTRY_TOKEN=dummy tidekeeper validate --config examples/oci/valid/basic.yaml
```

Each provider directory has three kinds of example:

- `<provider>/valid/`: minimal configurations that pass `validate` (exit 0), one per
  authentication type. Start here.
- `<provider>/invalid/`: common mistakes; the header states the expected exit code, path and
  message.
- `<provider>/complete.yaml`: every setting the provider supports, commented: run settings,
  defaults and safeguards, local and remote clusters, snapshot and external usage sources,
  discovery, preflight, protected references, every rule type the provider can apply, and
  per-repository overrides. A map to copy from, not a starting point. It also validates
  (exit 0, with warnings for the opt-in features it turns on).

Other directories:

- `use-cases/`: cookbook recipes (provider `oci`, so `tidekeeper-oci` validates them too).
- `ci/`: a GitHub Actions workflow that posts a plan on pull requests
  ([guide](../docs/guides/ci.md)).

## Several providers

A configuration file names **one** provider and may hold many registries of it. For several
providers, write one file per provider and run each provider's binary (or the all-in-one
`tidekeeper`) on its own file. With the Helm chart, one release manages them all through its
`providers` map, one instance per provider, even two instances of the same provider:
[`charts/tidekeeper/ci/multi-provider.yaml`](../charts/tidekeeper/ci/multi-provider.yaml).

Every name, endpoint and identifier is fictitious. Secrets are referenced through environment
variables (`REGISTRY_PASSWORD`, `REGISTRY_TOKEN`, `CLUSTER_TOKEN`, ...), never written in the
files.
