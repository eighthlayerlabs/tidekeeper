# Examples

Validate any example with the all-in-one binary (`make validate-config` runs all of them):

```sh
REGISTRY_PASSWORD=dummy REGISTRY_TOKEN=dummy tidekeeper validate --config examples/oci/valid/basic.yaml
```

- `<provider>/valid/`: configurations that pass `validate` (exit 0) with the preferred authentication.
- `<provider>/invalid/`: common mistakes; the header states the expected exit code, path and message.
- `use-cases/`: cookbook recipes (provider `oci`, so `tidekeeper-oci` validates them too).

Every name, endpoint and identifier is fictitious. Secrets are referenced through environment
variables (`REGISTRY_PASSWORD`, `REGISTRY_TOKEN`), never written in the files.
