# Authentication guides

One guide per provider and authType (spec 5.5). Skeletons were created in F0 from the provider
research; each is completed with the adapter that uses it. Secrets are always referenced (env,
file, mounted Secret, external manager), never inline. Discouraged types are blocked unless an
explicit, recorded exception is configured.

| Provider | authType | Status |
|---|---|---|
| acr | [workload-identity](acr/workload-identity.md) | preferred |
| acr | [managed-identity](acr/managed-identity.md) | supported |
| acr | [client-secret](acr/client-secret.md) | supported (not recommended in-cluster) |
| acr | [client-cert](acr/client-cert.md) | supported |
| acr | [static-token](acr/static-token.md) | exception |
| acr | [basic](acr/basic.md) (admin user) | discouraged |
| ecr | [workload-identity](ecr/workload-identity.md) (IRSA, Pod Identity) | preferred |
| ecr | [oidc](ecr/oidc.md) | supported |
| ecr | [static-token](ecr/static-token.md) (IAM keys) | discouraged |
| gar | [workload-identity](gar/workload-identity.md) | preferred |
| gar | [oidc](gar/oidc.md) | supported |
| gar | [managed-identity](gar/managed-identity.md) | supported |
| gar | [key-file](gar/key-file.md) | discouraged |
| gar | [static-token](gar/static-token.md) | ad hoc only |
| ghcr | [static-token](ghcr/static-token.md) | only option (no OIDC documented) |
| dockerhub | [static-token](dockerhub/static-token.md) | preferred |
| dockerhub | [basic](dockerhub/basic.md) | discouraged |
| digitalocean | [static-token](digitalocean/static-token.md) | preferred (no OIDC available) |
| digitalocean | [docker-config](digitalocean/docker-config.md) | supported |
| harbor / ovh | [robot-account](harbor/robot-account.md) | preferred |
| harbor / ovh | [oidc-cli-secret](harbor/oidc-cli-secret.md) | supported |
| harbor / ovh | [basic](harbor/basic.md) | discouraged |
| oci | [basic](oci/basic.md) | supported |
| oci | [static-token](oci/static-token.md) | supported |
| oci | [docker-config](oci/docker-config.md) | supported (no credential helpers) |
| oci | [client-cert](oci/client-cert.md) | supported |
| oci | [anonymous](oci/anonymous.md) | discouraged (local tests, public mirrors) |

authType vocabulary added by the research beyond the spec list: `client-secret`,
`robot-account`, `oidc-cli-secret`.
