# 0012. Provider scope

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D12)

## Decision

- v1: ACR, ECR, GAR (including `*.gcr.io`, hosted on Artifact Registry as gcr.io repositories),
  Docker Hub, DigitalOcean, Harbor (self-hosted and OVHcloud Managed Private Registry, which is
  Harbor-based; `provider: harbor | ovh`), GHCR, generic OCI.
- v1.x: Quay and GitLab Container Registry, after source verification.
- On demand: Artifactory, Nexus, Gitea/Forgejo, OpenShift, Oracle OCIR, IBM, Alibaba, Tencent,
  Huawei, Scaleway, ECR Public. Zot is covered by the generic OCI adapter and tested from v1.
- Generic OCI exposes no push/pull dates; age rules use the image config `created` and
  `validate` rejects rules needing missing data.

Sources and per-provider details: `docs/providers/*.md`.
