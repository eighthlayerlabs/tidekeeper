{{/* Static checks that mirror the Go validator (ADR 0026). Errors stop the
     release; the full validation runs in the hook and before every run. */}}
{{- define "tidekeeper.validate" -}}
{{- $root := . -}}
{{- if not (has .Values.mode (list "cronjob" "job" "deployment")) -}}
{{- fail (printf "mode must be cronjob, job or deployment, got %q" .Values.mode) -}}
{{- end -}}
{{- if and .Values.metrics.enabled (ne .Values.mode "deployment") -}}
{{- fail "metrics.enabled needs mode: deployment (CronJob and Job runs end before a scrape)" -}}
{{- end -}}
{{- $endpoints := dict -}}
{{- range $key, $spec := .Values.providers -}}
{{- if ne (toString $spec.enabled) "false" -}}
{{- $cfg := default dict $spec.config -}}
{{- if and $spec.existingConfigMap $spec.registrySchedules -}}
{{- fail (printf "providers.%s: registrySchedules needs config, not existingConfigMap (the chart splits the registries)" $key) -}}
{{- end -}}
{{- if and (not $spec.existingConfigMap) (not $cfg.registries) -}}
{{- fail (printf "providers.%s: config.registries is empty (or set existingConfigMap)" $key) -}}
{{- end -}}
{{- if hasKey $cfg "clusters" -}}
{{- fail (printf "providers.%s.config.clusters: define clusters once in values.clusters; the chart injects them (ADR 0025)" $key) -}}
{{- end -}}
{{- if $cfg.schedule -}}
{{- fail (printf "providers.%s.config.schedule: schedules live in the chart (providers.%s.schedule), not in the configuration (ADR 0006)" $key $key) -}}
{{- end -}}
{{- $names := dict -}}
{{- range $i, $r := ($cfg.registries | default list) -}}
{{- if hasKey $names $r.name -}}
{{- fail (printf "providers.%s.config.registries[%d]: duplicate registry name %q" $key $i $r.name) -}}
{{- end -}}
{{- $_ := set $names $r.name true -}}
{{- $ep := printf "%s|%s" (include "tidekeeper.binary" (include "tidekeeper.provider" (dict "key" $key "spec" $spec))) $r.endpoint -}}
{{- if hasKey $endpoints $ep -}}
{{- fail (printf "registry %s is managed by two configurations (%s and providers.%s): one registry, one manager (ADR 0015)" $r.endpoint (get $endpoints $ep) $key) -}}
{{- end -}}
{{- $_ = set $endpoints $ep (printf "providers.%s" $key) -}}
{{- range $j, $rule := ($r.rules | default list) -}}
{{- range $sel := list $rule.keep $rule.delete -}}
{{- if and $sel $sel.tagRegex -}}
{{- $_ := mustRegexMatch $sel.tagRegex "" -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- range $reg, $_ := default dict $spec.registrySchedules -}}
{{- if not (hasKey $names $reg) -}}
{{- fail (printf "providers.%s.registrySchedules.%s: no such registry in config.registries" $key $reg) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
