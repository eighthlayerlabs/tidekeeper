#!/usr/bin/env bash
# Chart checks (ADR 0026, 0045). Usage (through make):
#   hack/chart.sh schema   regenerate charts/tidekeeper/values.schema.json
#   hack/chart.sh docs     regenerate charts/tidekeeper/README.md (helm-docs)
#   hack/chart.sh test     schema and docs up to date, lint, unittest, kubeconform, Go/Helm parity
source "$(dirname "$0")/lib.sh"
require_dev

chart=charts/tidekeeper

# schema embeds the binary's config schema in the values schema: the
# config's own $defs move under $defs.config, its refs are rewritten, and
# version/provider become optional (the chart sets them).
schema() {
  jq --slurpfile cfg schema/config.v1.schema.json '
    ($cfg[0] | del(."$schema", ."$id") | .required = ["registries"]
      | walk(if type == "object" and has("$ref") and (."$ref" | startswith("#/$defs/"))
             then ."$ref" |= sub("^#/\\$defs/"; "#/$defs/config/$defs/") else . end)) as $c
    | ."$defs".config = $c' "$chart/values.schema.tmpl.json" > "$chart/values.schema.json"
}

docs() {
  helm-docs --chart-search-root "$chart" --template-files README.md.gotmpl > /dev/null
}

unchanged() {
  local f="$1"
  git diff --quiet -- "$f" || { git --no-pager diff --stat -- "$f"; die "$f is outdated: run 'make chart-$2' and commit it"; }
}

test_chart() {
  schema && unchanged "$chart/values.schema.json" schema
  docs && unchanged "$chart/README.md" docs
  local values out
  for values in "$chart"/ci/*.yaml; do
    info "helm lint / kubeconform with ${values}"
    helm lint --strict "$chart" -f "$values" > /dev/null
    out="$(mktemp --suffix .yaml)" # kubeconform skips files without a .yaml extension
    helm template t "$chart" -f "$values" > "$out"
    kubeconform -strict -summary -kubernetes-version 1.30.0 -skip ExternalSecret,ServiceMonitor "$out"
  done
  info "helm unittest"
  helm unittest --strict "$chart"
  info "Go/Helm validation parity (test/fixtures/conflicts)"
  go test -count=1 -tags chart ./test/chart/...
}

case "${1:-}" in
  schema) schema ;;
  docs) docs ;;
  test) test_chart ;;
  *) die "usage: $0 schema|docs|test" ;;
esac
