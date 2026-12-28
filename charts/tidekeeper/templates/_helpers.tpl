{{/* Names */}}
{{- define "tidekeeper.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "tidekeeper.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else if contains (include "tidekeeper.name" .) .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name (include "tidekeeper.name" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "tidekeeper.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" }}
app.kubernetes.io/name: {{ include "tidekeeper.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "tidekeeper.selectorLabels" -}}
app.kubernetes.io/name: {{ include "tidekeeper.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{/* The provider of an instance: providers.<key>.provider, default the key. */}}
{{- define "tidekeeper.provider" -}}
{{- default .key .spec.provider -}}
{{- end -}}

{{/* Binary name: the DigitalOcean binary is tidekeeper-do. */}}
{{- define "tidekeeper.binary" -}}
{{- $p := . -}}
{{- if or (eq $p "digitalocean") (eq $p "do") -}}do{{- else if eq $p "ovh" -}}harbor{{- else -}}{{ $p }}{{- end -}}
{{- end -}}

{{- define "tidekeeper.image" -}}
{{- $root := .root -}}
{{- $img := printf "%s/tidekeeper-%s" $root.Values.image.repository (include "tidekeeper.binary" .provider) -}}
{{- if $root.Values.image.digest -}}
{{- printf "%s@%s" $img $root.Values.image.digest -}}
{{- else -}}
{{- printf "%s:%s" $img (default $root.Chart.AppVersion $root.Values.image.tag) -}}
{{- end -}}
{{- end -}}

{{/* Schedule: explicit, or a fixed minute and hour from a hash of the
     workload name inside the window (ADR 0006). */}}
{{- define "tidekeeper.schedule" -}}
{{- if .explicit -}}
{{- .explicit -}}
{{- else -}}
{{- $h := .name | adler32sum | atoi -}}
{{- $w := .root.Values.schedules.window -}}
{{- $hours := max 1 (int $w.hours) -}}
{{- printf "%d %d * * *" (mod $h 60) (add (int $w.startHour) (mod (div $h 60) $hours)) -}}
{{- end -}}
{{- end -}}

{{/* workloads: a list of {instance, provider, name, registries, schedule,
     spec}. The main workload of an instance runs every registry without its
     own schedule; each registrySchedules entry gets one workload, so two
     workloads never manage the same registry (ADR 0006). */}}
{{- define "tidekeeper.workloads" -}}
{{- $root := . -}}
{{- $out := list -}}
{{- range $key, $spec := .Values.providers -}}
{{- if ne (toString $spec.enabled) "false" -}}
{{- $provider := include "tidekeeper.provider" (dict "key" $key "spec" $spec) -}}
{{- $own := default dict $spec.registrySchedules -}}
{{- $all := list -}}
{{- range ((default dict $spec.config).registries | default list) -}}
{{- $all = append $all .name -}}
{{- end -}}
{{- $main := list -}}
{{- range $all -}}
{{- if not (hasKey $own .) -}}{{- $main = append $main . -}}{{- end -}}
{{- end -}}
{{- $base := printf "%s-%s" (include "tidekeeper.fullname" $root) $key | trunc 52 | trimSuffix "-" -}}
{{- if or $main $spec.existingConfigMap -}}
{{- $out = append $out (dict "instance" $key "provider" $provider "name" $base "registries" $main "explicit" (default "" $spec.schedule) "spec" $spec) -}}
{{- end -}}
{{- range $reg := keys $own | sortAlpha -}}
{{- $name := printf "%s-%s" $base $reg | trunc 52 | trimSuffix "-" -}}
{{- $out = append $out (dict "instance" $key "provider" $provider "name" $name "registries" (list $reg) "explicit" (get $own $reg) "spec" $spec) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- toJson $out -}}
{{- end -}}

{{/* The configuration document of one workload. */}}
{{- define "tidekeeper.config" -}}
{{- $w := .w -}}
{{- $cfg := deepCopy (default dict $w.spec.config) -}}
{{- $regs := list -}}
{{- range ($cfg.registries | default list) -}}
{{- if has .name $w.registries -}}{{- $regs = append $regs . -}}{{- end -}}
{{- end -}}
{{- $_ := set $cfg "registries" $regs -}}
{{- $_ = set $cfg "version" 1 -}}
{{- $_ = set $cfg "provider" $w.provider -}}
{{- if .root.Values.clusters -}}{{- $_ = set $cfg "clusters" .root.Values.clusters -}}{{- end -}}
{{- toYaml $cfg -}}
{{- end -}}

{{- define "tidekeeper.serviceAccountName" -}}
{{- printf "%s-%s" (include "tidekeeper.fullname" .root) .instance | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "tidekeeper.clusterNames" -}}
{{- $n := list -}}
{{- range .Values.clusters -}}{{- $n = append $n .name -}}{{- end -}}
{{- join "," $n -}}
{{- end -}}

{{/* The container env shared by runs, the init validation and the hook. */}}
{{- define "tidekeeper.env" -}}
- name: TIDEKEEPER_WORKLOAD
  value: {{ .workload | quote }}
- name: TIDEKEEPER_LOG_FORMAT
  value: {{ .root.Values.logFormat | quote }}
- name: TIDEKEEPER_LOG_LEVEL
  value: {{ .root.Values.logLevel | quote }}
- name: XDG_STATE_HOME
  value: /tmp
- name: POD_NAME
  valueFrom: {fieldRef: {fieldPath: metadata.name}}
- name: POD_NAMESPACE
  valueFrom: {fieldRef: {fieldPath: metadata.namespace}}
{{- if .root.Values.apply.enabled }}
- name: TIDEKEEPER_APPLY
  value: "true"
{{- end }}
{{- with .spec.env }}
{{ toYaml . }}
{{- end }}
{{- end -}}

{{- define "tidekeeper.mounts" -}}
- name: config
  mountPath: /etc/tidekeeper
  readOnly: true
- name: tmp
  mountPath: /tmp
{{- with .spec.volumeMounts }}
{{ toYaml . }}
{{- end }}
{{- end -}}

{{- define "tidekeeper.volumes" -}}
- name: config
  configMap:
    name: {{ .configMap }}
- name: tmp
  emptyDir: {}
{{- with .spec.volumes }}
{{ toYaml . }}
{{- end }}
{{- end -}}

{{- define "tidekeeper.configMapName" -}}
{{- if .w.spec.existingConfigMap -}}{{ .w.spec.existingConfigMap }}{{- else -}}{{ .w.name }}{{- end -}}
{{- end -}}

{{/* The pod spec of one workload. */}}
{{- define "tidekeeper.pod" -}}
{{- $root := .root -}}
{{- $w := .w -}}
{{- $spec := $w.spec -}}
{{- $ctx := dict "root" $root "spec" $spec "workload" .kind -}}
serviceAccountName: {{ include "tidekeeper.serviceAccountName" (dict "root" $root "instance" $w.instance) }}
{{- with $root.Values.imagePullSecrets }}
imagePullSecrets: {{ toYaml . | nindent 2 }}
{{- end }}
securityContext: {{ toYaml $root.Values.podSecurityContext | nindent 2 }}
{{- if .restartPolicy }}
restartPolicy: {{ .restartPolicy }}
{{- end }}
{{- if $root.Values.validation.initContainer }}
initContainers:
  - name: validate
    image: {{ include "tidekeeper.image" (dict "root" $root "provider" $w.provider) }}
    imagePullPolicy: {{ $root.Values.image.pullPolicy }}
    args: [validate, --config, /etc/tidekeeper/config.yaml]
    env: {{ include "tidekeeper.env" $ctx | nindent 6 }}
    {{- with $spec.envFrom }}
    envFrom: {{ toYaml . | nindent 6 }}
    {{- end }}
    volumeMounts: {{ include "tidekeeper.mounts" $ctx | nindent 6 }}
    securityContext: {{ toYaml $root.Values.securityContext | nindent 6 }}
    resources: {{ toYaml (default $root.Values.resources $spec.resources) | nindent 6 }}
{{- end }}
containers:
  - name: tidekeeper
    image: {{ include "tidekeeper.image" (dict "root" $root "provider" $w.provider) }}
    imagePullPolicy: {{ $root.Values.image.pullPolicy }}
    args: {{ toJson .args }}
    {{- with .ports }}
    ports: {{ toYaml . | nindent 6 }}
    {{- end }}
    env: {{ include "tidekeeper.env" $ctx | nindent 6 }}
    {{- with $spec.envFrom }}
    envFrom: {{ toYaml . | nindent 6 }}
    {{- end }}
    volumeMounts: {{ include "tidekeeper.mounts" $ctx | nindent 6 }}
    securityContext: {{ toYaml $root.Values.securityContext | nindent 6 }}
    resources: {{ toYaml (default $root.Values.resources $spec.resources) | nindent 6 }}
    {{- with .probe }}
    livenessProbe: {{ toYaml . | nindent 6 }}
    {{- end }}
volumes: {{ include "tidekeeper.volumes" (dict "spec" $spec "configMap" (include "tidekeeper.configMapName" (dict "w" $w))) | nindent 2 }}
{{- with $root.Values.nodeSelector }}
nodeSelector: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with $root.Values.tolerations }}
tolerations: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with $root.Values.affinity }}
affinity: {{ toYaml . | nindent 2 }}
{{- end }}
{{- end -}}

{{- /* Pod labels and annotations. .annotations (optional) are merged over
podAnnotations; tidekeeper.io/workload tells apart the workloads of one
instance split by registrySchedules (Deployment selectors must not overlap). */ -}}
{{- define "tidekeeper.podMeta" -}}
labels:
  {{- include "tidekeeper.selectorLabels" .root | nindent 2 }}
  tidekeeper.io/instance: {{ .w.instance }}
  tidekeeper.io/workload: {{ .w.name | trunc 63 | trimSuffix "-" }}
  {{- with .w.spec.podLabels }}
  {{- toYaml . | nindent 2 }}
  {{- end }}
{{- with merge (dict) (.annotations | default (dict)) (.root.Values.podAnnotations | default (dict)) }}
annotations: {{ toYaml . | nindent 2 }}
{{- end }}
{{- end -}}

{{- define "tidekeeper.workloadAnnotations" -}}
tidekeeper.io/registries: {{ join "," .w.registries | quote }}
tidekeeper.io/clusters: {{ include "tidekeeper.clusterNames" .root | quote }}
{{- end -}}
