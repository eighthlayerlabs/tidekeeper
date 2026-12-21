# 0020. Library choices

- Status: accepted (versions and transitive counts confirmed by `make deps` in F1/F2)
- Date: 2026-12-17
- Deciders: implementer (spec D20, P16)

| Need | Choice | Standard-library alternative and why it is (not) used |
|---|---|---|
| CLI | `flag` with one `FlagSet` per subcommand and a small internal dispatcher | Chosen: stdlib. Frameworks (cobra) add modules for little gain |
| Logging | `log/slog` (JSONHandler default, TextHandler opt-in) | Chosen: stdlib |
| YAML | `go.yaml.in/yaml/v3` (maintained successor of the archived `gopkg.in/yaml.v3`) | No YAML in stdlib. Verified in F2: decoding into `yaml.Node` does not reject duplicate keys, so the loader walks the node tree and reports duplicates with line numbers (tested) |
| JSON duplicate keys | Own check walking `encoding/json` `Decoder.Token()` | Chosen: stdlib; `encoding/json` silently keeps the last key |
| JSON Schema | `github.com/santhosh-tekuri/jsonschema/v6` (draft 2020-12) | Writing a validator is error-prone; measured core+YAML+schema prototype links 3 modules |
| Cron parser | Own 5-field parser (+ `@hourly`, `@daily`, …, `CRON_TZ=`), fuzzed | Chosen: own, small and testable; `time/tzdata` embedded for scratch images |
| Semver | Own parser for `semverKeep`, fuzzed | Chosen: own; the needed subset is small |
| Wizard TUI | Own prompt package over stdlib + `golang.org/x/term` (raw mode for selection) in the separate `tidekeeper-init` binary | Full TUI frameworks pull many modules; revisit if UX is insufficient |
| OCI Distribution client | `oras.land/oras-go/v2` (v2.7.1 when researched; 6.4 MB / 4 modules measured) | Token auth (realm handling, SSRF protection), pagination caps and the referrers fallback are security-relevant; go-containerregistry has a larger graph. Provider REST APIs (ACR `/acr/v1`, Harbor, GHCR, Docker Hub, DigitalOcean) stay on net/http |
| Tests | `testing`, `net/http/httptest` | No assertion or mock libraries |
| Identity | azidentity, aws-sdk-go-v2 (config, credentials, ecr, sts presign), golang.org/x/oauth2/google | Never reimplemented (P16) |

Every direct dependency gets an entry in `docs/dependencies.md` before it is added.
