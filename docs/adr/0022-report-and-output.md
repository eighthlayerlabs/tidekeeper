# 0022. Plan/apply report and output formats

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D23, R2)
- Related: spec 5.8

## Decision

1. Both plan and apply produce a report: header (runId, version, binary, provider,
   referenceTime, config hash, plan hash, mode, missing apply key, disclaimer), effective config
   per repository with override origins, usage sources and acknowledgements, per-digest detail
   (tags, size, dates, decision, winning rule, losing votes, concrete usage), apply outcome per
   action (`deleted`, `untagged`, `noop` on 404, `skipped-changed`, `skipped-locked`, `failed`
   with error), warnings, summaries (repository, registry, global) and a recovery record per
   deleted digest or removed tag including the original manifest JSON.
2. JSON is the default everywhere, TTY or not (overrides spec 5.8 "text on TTY"):
   - logs: one JSON object per line on stderr (slog), Datadog-compatible attributes;
     `--log-format text` opt-in, `--no-color`;
   - report: deterministic, schema-versioned JSON on stdout or `--report-file`;
     `--output-format table|markdown` opt-in; `--pretty` indents JSON.
3. Formats rendered with stdlib only (`encoding/json`, `text/template`, `text/tabwriter`).
4. Kubernetes destinations: per-registry summary ConfigMap (1 MiB limit) and full report as OCI
   artifact, HTTPS PUT or PVC file.
5. Central secret redaction applied to logs and reports, covered by tests.
6. Documentation ships jq recipes. Notifications (webhook with Markdown) deferred to v1.x.
