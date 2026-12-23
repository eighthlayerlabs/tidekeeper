# Contributing to tidekeeper

Thanks for helping. tidekeeper deletes data from registries, so correctness and safety come
first: small changes, tests for every behaviour, and no new dependency without a reason.

## Development environment

Everything builds, lints and tests inside the development container
(`build/Dockerfile.dev`). You only need Docker and `make` on the host:

```sh
make dev-image      # build the toolchain image once
make test-unit      # any target runs inside the container automatically
make dev-shell      # interactive shell with the full toolchain
```

Useful targets: `make lint`, `make vuln`, `make deps`, `make cover`, `make build PROVIDER=oci`,
`make registry-up`, `make kind-up`. Run `make help` for the full list.

### The local test registry

`make registry-up` starts `registry:3` in the container `tidekeeper-registry` on
`127.0.0.1:5000` (plain HTTP, no authentication, deletes enabled). Its images are synthetic:
tiny layers with a creation date set in the image config, made by `tk-seed` (`make run-local`)
and by the tests. They cannot run; they exist to be listed, planned and deleted.

| Repositories | Made by |
|---|---|
| `demo/web`, `demo/api` | `make run-local`, `make demos`: ages, shared digests, an undated image, a multi-arch index |
| `kindusage/*` | `make test-usage`: images referenced by the kind workloads |
| `tidekeeper/usage` | usage snapshots published as OCI artifacts (one tag per cluster) |
| `it…/*`, `usage…/*` | integration tests; unique names per run, they accumulate |

To look inside:

```sh
make registry-ls                  # repository, tag, digest, kind, creation date
make registry-ls REPO=demo        # only repositories starting with demo

curl -s http://127.0.0.1:5000/v2/_catalog            # use 127.0.0.1: on macOS localhost is IPv6
curl -s http://127.0.0.1:5000/v2/demo/web/tags/list
curl -s -H "Accept: application/vnd.oci.image.manifest.v1+json" \
  http://127.0.0.1:5000/v2/demo/web/manifests/v1.0.0

docker exec -it tidekeeper-registry sh             # the storage as files
ls /var/lib/registry/docker/registry/v2/repositories/demo/web/_manifests/tags/
```

## Code style

- Small functions with a single responsibility, pure where possible, each with its own test.
- I/O (network, disk, clock, environment) behind injectable interfaces.
- The core never imports provider SDKs, Kubernetes libraries or TUI libraries.
- Comments in English: a doc comment on every package and exported identifier; explain *why*,
  not *what*. No noise comments.
- Wrap errors with context; no panics in business logic.
- `golangci-lint` enforces formatting (gofumpt, goimports), complexity limits and `depguard`.

## Dependencies

Read [ADR 0028](docs/adr/0028-dependency-policy.md). The standard library comes first. A new
direct dependency needs an entry in [`docs/dependencies.md`](docs/dependencies.md) (purpose,
binaries, stdlib alternative and why it is rejected, license, maintenance, transitive count,
vulnerability history) in the same pull request. `make deps` must pass and its report diff must
be committed. Security-sensitive code (request signing, identity flows, TLS) always uses the
official library.

## Adding things

- **A provider:** research first in `docs/providers/<name>.md` with official sources (template in
  `docs/providers/_template.md`), then an adapter implementing the provider interface
  (`docs/design.md` §2.2), contract tests with sanitized fixtures and auth guides in
  `docs/auth/<name>/`. An adapter that needs an SDK gets its own module in
  `providers/<name>/` (copy `providers/acr/go.mod`'s `replace`, add it to `go.work`, a depguard
  list in `.golangci.yml` and a Dependabot entry; [ADR 0035](docs/adr/0035-provider-modules-in-practice.md)).
  Name contract tests `TestContract*` so `make test-contract` runs them.
- **An authType:** guide in `docs/auth/<provider>/<authType>.md`, validation in phase 4, wizard
  steps, and tests.
- **A rule:** semantics consistent with [ADR 0008](docs/adr/0008-rule-model.md), unit tests for
  limits and ties, a reference entry and a cookbook example.
- **A wizard extension:** register questions and steps through the wizard interface; do not edit
  the wizard core.

## Commits and pull requests

- [Conventional Commits](https://www.conventionalcommits.org/) (`feat(policy): …`,
  `fix(acr): …`), small and focused. release-please builds the changelog from them.
- Every commit must be signed off under the
  [Developer Certificate of Origin](https://developercertificate.org/): `git commit -s`.
  A CI check rejects commits without `Signed-off-by`.
- Fill in the pull request template, including the dependency section.

## Reporting security issues

Never open a public issue for a vulnerability. See [SECURITY.md](SECURITY.md).
