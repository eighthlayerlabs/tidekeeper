# Research: Structured logging for tidekeeper (Datadog first)

Status: research notes, 2026-12-17. Goal: tidekeeper writes one JSON object per line to stdout using Go's `log/slog`. In Kubernetes the Datadog Agent collects these lines, and they should parse into Datadog's reserved and standard attributes with no custom pipeline.

Conventions: source tags such as `[D1]` resolve in [Sources](#sources). Everything was **consulted 2026-12-17**. **UNVERIFIED** means the official pages consulted do not confirm the claim. **Recommendation** marks a tidekeeper design choice, not a documented fact.

---

## 1. Datadog JSON preprocessing (reserved attributes)

Datadog runs "Preprocessing for JSON logs" before any pipeline. It is driven by reserved attributes [D1]:

| Reserved | JSON keys recognized by default | Notes |
|---|---|---|
| **date** | `@timestamp`, `timestamp`, `_timestamp`, `Timestamp`, `eventTime`, `date`, `published_date`, `syslog.timestamp` | Accepted formats: **ISO8601, UNIX (milliseconds epoch), RFC3164**. Datadog rejects logs dated more than 18 h in the past [D1]. The date remapper page says logs can be "up to 18 hours in the past and two hours in the future" [D2]. **`time` (slog's default key) is NOT in the list** |
| **message** | `message`, `msg`, `log` | `msg` (slog default) is recognized [D1] |
| **status** | `status`, `severity`, `level`, `syslog.severity` | `level` (slog default) is recognized [D1] |
| **service** | `service`, `syslog.appname`, `dd.service` | The Agent also sets it [D1] |
| **host** | `host`, `hostname`, `syslog.hostname` | **In Kubernetes, a JSON `host`/`hostname` key overrides the Agent hostname and the log loses host-level tags.** Datadog recommends clearing these attributes [D1] |
| **source** | `ddsource` | [D1] |
| **trace_id** | `dd.trace_id`, `contextMap.dd.trace_id`, `named_tags.dd.trace_id`, `trace_id` | [D1] |
| **span_id** | `dd.span_id`, `contextMap.dd.span_id`, `named_tags.dd.span_id`, `span_id` | [D1] |

You can change these defaults in the Datadog UI (Pipelines → Preprocessing for JSON logs) [D1].

### Status value mapping (status remapper) [D3]

| Input (case-insensitive) | Datadog status |
|---|---|
| integers 0–7 | syslog severity |
| begins with `emerg` or `f` | emerg (0) |
| begins with `a` | alert (1) |
| begins with `c` | critical (2) |
| begins with `err` | error (3) |
| begins with `w` | warning (4) |
| begins with `n` | notice (5) |
| begins with `i` | info (6) |
| begins with `d`, `t`, `v`, `trace`, `verbose` | debug (7) |
| begins with `o` or `s`, or `OK`/`Success` | OK |

### Standard attributes relevant to tidekeeper [D4][D5][D6]

| Attribute | Type | Meaning |
|---|---|---|
| `logger.name` | string | Name of the logger [D5] |
| `logger.version` | string | Logger version [D5] |
| `error.kind` | string | Error type or kind (or code) [D5][D6] |
| `error.message` | string | Error message [D6] |
| `error.stack` | string | Stack trace, which "must be a valid stack trace" for Error Tracking [D6] |
| `duration` | number | **Nanoseconds**. Datadog recommends remapping durations to it [D5] |
| `env`, `service`, `version` | tags | Unified Service Tagging (§2) [D4][D7] |

Error Tracking for Logs requires `error.kind` or `error.stack`, a service, and a status of ERROR, CRITICAL, ALERT or EMERGENCY [D6].

## 2. Unified Service Tagging (UST) in Kubernetes [D7]

- Add the labels `tags.datadoghq.com/env`, `tags.datadoghq.com/service` and `tags.datadoghq.com/version` to **both** the workload (Deployment or CronJob) and the pod template.
- "For APM-enabled applications additionally set the environment variables `DD_ENV`, `DD_SERVICE`, and `DD_VERSION`". The documented way is through the Downward API from those labels (`fieldPath: metadata.labels['tags.datadoghq.com/env']`).
- The Agent uses Autodiscovery to detect env, service and version from labels and env vars and applies them to collected data.

```yaml
metadata:
  labels:
    tags.datadoghq.com/env: "prod"
    tags.datadoghq.com/service: "tidekeeper"
    tags.datadoghq.com/version: "0.1.0"
```

**Recommendation:** tidekeeper has no APM, so the labels are enough. Optionally, tidekeeper can read `DD_SERVICE`, `DD_ENV` and `DD_VERSION` when they are set and emit them as `service`, `env` and `version` keys, so logs shipped by non-Datadog collectors carry the same values.

## 3. How the Agent collects Kubernetes container logs [D8][D9]

- Applications write to stdout and stderr. Kubernetes stores the streams under `/var/log/pods`, and the Agent tails them. On Docker runtime nodes these are symlinks into `/var/lib/docker/containers`. The Agent needs read access [D8].
- Collection from all containers requires `containerCollectAll: true` (Helm `datadog.logs.containerCollectAll`, Operator `features.logCollection.containerCollectAll`). Otherwise you need per-container Autodiscovery config (`ad.datadoghq.com/<container>.logs` annotation) [D8].
- "If logs are in JSON format, Datadog automatically parses the log messages to extract log attributes" [D9]. Datadog "strongly encourages" JSON output to avoid custom parsing [D9].
- Configuring a file log source replaces automatic stdout/stderr collection for that container [D8].
- Whether lines from stderr get a default `status` of error when no status attribute is present is **UNVERIFIED**. Always emit an explicit level.

**Recommendation:** write one JSON object per line to **stdout**, including errors, and keep stack traces inside the JSON (`error.stack`) so multi-line aggregation is never needed.

## 4. Go `log/slog` JSONHandler

| Item | Behavior | Source |
|---|---|---|
| Built-in keys | `slog.TimeKey = "time"`, `slog.LevelKey = "level"`, `slog.MessageKey = "msg"`, `slog.SourceKey = "source"` | [G1] |
| Time value | "If the Record's time is zero, the time is omitted. Otherwise, the key is "time" and the value is output as with `json.Marshal`" | [G1] |
| `time.Time` JSON form | "a quoted string in the RFC 3339 format with sub-second precision" (nanoseconds). The TextHandler, by contrast, uses millisecond precision | [G2][G1] |
| Level value | Result of `Level.String()`: `DEBUG`, `INFO`, `WARN`, `ERROR`. Values between levels get an offset, e.g. `INFO+2` | [G1] |
| Level constants | `LevelDebug=-4`, `LevelInfo=0`, `LevelWarn=4`, `LevelError=8` | [G1] |
| `ReplaceAttr` | Called for every non-group attr, including built-ins `time`, `level`, `source`, `msg`. Can rename keys, convert types, or drop the attr by returning a zero `Attr`. `groups` lists the open groups | [G1] |

Under the §1 status table, slog's level strings already map correctly: `DEBUG`→debug, `INFO`/`INFO+2`→info, `WARN`→warning, `ERROR`→error. The only built-in key Datadog does **not** recognize is `time`.

### Recommended mapping

| slog output (default) | Emit as | Why |
|---|---|---|
| `time` (RFC3339Nano) | `timestamp`, as RFC3339 with milliseconds in UTC (`2006-01-02T15:04:05.000Z07:00`) | `time` is not a recognized date key, `timestamp` is. ISO8601 is accepted [D1]. Millisecond precision is a **Recommendation** (Datadog does not say whether it keeps sub-millisecond precision: **UNVERIFIED**) |
| `level` (`INFO`…) | `level` unchanged (or `status`) | Both are recognized [D1]. The values map per [D3] |
| `msg` | `message` | Both are recognized [D1]. `message` is the most portable name |
| `source` (with `AddSource`) | `logger.method_name` / `logger.file` (**UNVERIFIED** that `logger.file` is standard), or drop it | Standard names come from [D5] |
| constant attr | `logger.name: "tidekeeper"` | [D5] |
| error attr | `error.kind` (Go type, e.g. `%T`), `error.message` (`err.Error()`), `error.stack` (optional) | [D5][D6] |
| durations | `duration` in **nanoseconds** (`time.Duration` is already int64 ns) | [D5] |
| registry or cluster host fields | **Never** use the key `host`/`hostname`. Use e.g. `registry.host`, `cluster.name` | [D1] host override |

```go
// Sketch (Recommendation), not taken from the docs.
h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
    Level: lvl, // *slog.LevelVar
    ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
        if len(groups) > 0 {
            return a
        }
        switch a.Key {
        case slog.TimeKey:
            return slog.String("timestamp", a.Value.Time().UTC().Format("2006-01-02T15:04:05.000Z07:00"))
        case slog.MessageKey:
            a.Key = "message"
        case "host", "hostname":
            a.Key = "target.host" // avoid Datadog host override
        }
        return a
    },
})
logger := slog.New(h).With(slog.String("logger.name", "tidekeeper"))
```

Note that `slog.Group("error", …)` nests as `{"error":{"kind":…}}`, which matches Datadog's dotted path `error.kind`. A flat key with a literal dot (`"error.kind"`) produces a different JSON shape. Whether Datadog treats the two identically is **UNVERIFIED**. **Recommendation:** use nested groups.

## 5. Other aggregators (brief)

| System | Key differences | Source |
|---|---|---|
| OpenTelemetry log data model | Fields `Timestamp` (uint64 ns since epoch), `ObservedTimestamp`, `SeverityText`, `SeverityNumber`, `Body`, plus Resource and Attributes. Exception semantic conventions (`exception.type`, `exception.message`, `exception.stacktrace`) are **UNVERIFIED** (page not consulted) | [O1] |
| Elastic ECS | `@timestamp` (base field), `message`, `log.level`, `log.logger`. Datadog also accepts `@timestamp` as a date key [D1] | [O2][O3] (elastic.co: vendor docs, outside the allowed-source list) |
| Grafana Loki | Labels must be low-cardinality ("Prefer fewer labels, which have bounded values"). JSON fields are extracted at query time with `\| json` | [O4][O5] (grafana.com: vendor docs, outside the allowed-source list) |

**Recommendation:** keep one canonical, configurable key mapping (default: Datadog-friendly `timestamp`, `level`, `message`). Optionally offer an `ecs` profile (`@timestamp`, `log.level`, `message`) and an `otel` profile. The JSON-per-line output stays the same for every aggregator.

---

## Sources

All consulted 2026-12-17.

| Tag | URL |
|---|---|
| D1 | <https://docs.datadoghq.com/logs/log_configuration/pipelines/> (section "Preprocessing") |
| D2 | <https://docs.datadoghq.com/logs/log_configuration/processors/log_date_remapper/> |
| D3 | <https://docs.datadoghq.com/logs/log_configuration/processors/log_status_remapper/> |
| D4 | <https://docs.datadoghq.com/logs/log_configuration/attributes_naming_convention/> |
| D5 | <https://docs.datadoghq.com/standard-attributes/> |
| D6 | <https://docs.datadoghq.com/logs/error_tracking/backend/> |
| D7 | <https://docs.datadoghq.com/getting_started/tagging/unified_service_tagging/> |
| D8 | <https://docs.datadoghq.com/containers/kubernetes/log/> |
| D9 | <https://docs.datadoghq.com/logs/log_collection/go/> |
| G1 | <https://pkg.go.dev/log/slog> |
| G2 | <https://pkg.go.dev/time#Time.MarshalJSON> |
| O1 | <https://opentelemetry.io/docs/specs/otel/logs/data-model/> |
| O2 | <https://www.elastic.co/docs/reference/ecs/ecs-base> |
| O3 | <https://www.elastic.co/docs/reference/ecs/ecs-log> |
| O4 | <https://grafana.com/docs/loki/latest/get-started/labels/> |
| O5 | <https://grafana.com/docs/loki/latest/query/log_queries/> |

<!-- Reference definitions for the numbered citations above. -->

[D1]: <https://docs.datadoghq.com/logs/log_configuration/pipelines/>
[D2]: <https://docs.datadoghq.com/logs/log_configuration/processors/log_date_remapper/>
[D3]: <https://docs.datadoghq.com/logs/log_configuration/processors/log_status_remapper/>
[D4]: <https://docs.datadoghq.com/logs/log_configuration/attributes_naming_convention/>
[D5]: <https://docs.datadoghq.com/standard-attributes/>
[D6]: <https://docs.datadoghq.com/logs/error_tracking/backend/>
[D7]: <https://docs.datadoghq.com/getting_started/tagging/unified_service_tagging/>
[D8]: <https://docs.datadoghq.com/containers/kubernetes/log/>
[D9]: <https://docs.datadoghq.com/logs/log_collection/go/>
[G1]: <https://pkg.go.dev/log/slog>
[G2]: <https://pkg.go.dev/time#Time.MarshalJSON>
[O1]: <https://opentelemetry.io/docs/specs/otel/logs/data-model/>
[O2]: <https://www.elastic.co/docs/reference/ecs/ecs-base>
[O3]: <https://www.elastic.co/docs/reference/ecs/ecs-log>
[O4]: <https://grafana.com/docs/loki/latest/get-started/labels/>
[O5]: <https://grafana.com/docs/loki/latest/query/log_queries/>
