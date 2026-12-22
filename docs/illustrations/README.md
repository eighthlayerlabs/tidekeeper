# Isometric diagrams

The diagrams in `docs/assets/illustrations/` explain how tidekeeper behaves. They are SVG drawn
by code (`build.py`, with the small engine in `iso.py`; Python 3 standard library only), so
labels are exact and every diagram can be regenerated.

```sh
make illustrations                                   # all of them
make dev-shell; python3 docs/illustrations/build.py lease   # just one
```

| Diagram | Explains | Used in |
|---|---|---|
| `decide` | rules vote, protections veto, safeguards limit | README, `docs/guides/concepts.md` |
| `fail-closed` | a cluster that does not answer protects instead of exposing | `docs/guides/concepts.md` |
| `indexes` | children follow their multi-arch index; index deleted first | `docs/guides/concepts.md` |
| `clock` | referenceTime, clock skew and every freshness window | `docs/guides/concepts.md` |
| `two-keys` | two keys, reviewed and fresh plan, the overlap | `docs/guides/apply.md` |
| `lease` | one run per registry: Lease, busy, lost, flock | `docs/guides/apply.md` |
| `topology` | pull and push, per cluster | `docs/guides/cluster-access.md` |
| `oci-write` | how `collect --publish` writes an OCI artifact | `docs/guides/cluster-access.md` |
| `aks` | cluster read access, Workload ID and ACR tokens | `docs/auth/acr/workload-identity.md` |

## Style

Sober technical diagrams (owner decision, 2026-12-22), in the brand of `docs/assets/BRIEF.md`:

- **Isometric** 30° projection; registries and clusters are thin platforms named at their front
  corner; the world is fitted left of the steps panel, and text never scales.
- **One colour, one role**: the logo's blue cube is an image; sand is tidekeeper itself (runs,
  collectors, its own artifacts) and the tide line; slate boxes are workloads and servers;
  violet is an identity provider. A dashed outline is an image the tide takes; fog is unknown
  usage.
- **Numbered**: sand badges in the scene match the numbered steps on the right. The steps say
  what the code does, with the real names of settings, commands and API calls.
- **One line of the keeper** at the bottom, the same voice as the recordings
  (`docs/demos/README.md`). Nothing else decorative.
- **Accurate first**: when behaviour changes, change the scene and regenerate. Each SVG carries
  a `<title>` and `<desc>` for screen readers.
