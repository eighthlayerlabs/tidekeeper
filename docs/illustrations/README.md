# Animated isometric diagrams

The diagrams in `docs/assets/illustrations/` explain how tidekeeper behaves. They are drawn by
code (`build.py`, with the small engine in `iso.py`; Python 3 standard library only), so labels
are exact and every diagram can be regenerated. Each scene is an animation: its numbered steps
play in order, then the diagram holds complete. The final state is also written as a static SVG.

```sh
make illustrations                 # every scene: SVG and GIF
make illustrations SCENE=lease     # just one
hack/contact.sh                    # review: six frames per GIF in tmp/sheets/
```

| Scene | Explains | Used in |
|---|---|---|
| `decide` | rules vote, protections veto, safeguards limit | README, `docs/guides/concepts.md` |
| `safeguards` | minAge, minKeep, circuit breakers | `docs/guides/concepts.md` |
| `fail-closed` | a cluster that does not answer protects instead of exposing | `docs/guides/concepts.md` |
| `indexes` | children follow their multi-arch index; index deleted first | `docs/guides/concepts.md` |
| `referrers` | a kept image keeps its signatures and SBOMs; with `orphanReferrers` they follow a deleted one | `docs/guides/concepts.md` |
| `clock` | referenceTime, clock skew and every freshness window | `docs/guides/concepts.md` |
| `validate` | the gates before any deletion, and their exit codes | `docs/guides/getting-started.md` |
| `two-keys` | two keys, reviewed and fresh plan, the overlap | `docs/guides/apply.md` |
| `lease` | one run per registry: Lease, busy, lost, flock | `docs/guides/apply.md` |
| `signals` | SIGTERM mid-apply: grace, not-run, exit 91 | `docs/guides/apply.md` |
| `topology` | pull and push, per cluster | `docs/guides/cluster-access.md` |
| `oci-write` | how `collect --publish` writes an OCI artifact | `docs/guides/cluster-access.md` |
| `usage` | what counts as usage, and what does not | `docs/guides/cluster-access.md` |
| `tags` | tags move, digests do not; unresolvable tags block | `docs/guides/cluster-access.md` |
| `lastsnapshot` | reuse of the last snapshot within maxAge | `docs/guides/cluster-access.md` |
| `aks` | cluster read access, Workload ID and ACR tokens | `docs/auth/acr/workload-identity.md` |
| `schedule` | `run --schedule`: one run at a time, fresh configuration | `docs/guides/scheduling.md` |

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
- **Motion explains, never decorates**: elements of a step fade in with it, arrows draw from
  source to target, images the tide takes sink into dashed outlines, tokens and documents
  travel along their path, fog drifts, a held Lease pulses. The active step is lit in the
  panel; later steps are dimmed.
- **One line of the keeper** types itself at the end, the same voice as the recordings
  (`docs/demos/README.md`). Nothing else decorative.
- **Accurate first**: when behaviour changes, change the scene and regenerate. Each SVG carries
  a `<title>` and `<desc>`; each GIF's alt text in the docs says what it shows.

## How a scene is written

```python
def scene_name():
    s = scene()                        # fitted world, brand background
    place_slab(s, 0, 0, 8, 4, "registry")
    with s.step(1):                    # everything here appears with step 1
        arrow(s, a, b, SKY, label="reads")
        badge(s, at(0, 0, 1), 1)
    with s.step(2.5):                  # fractional steps for sequences
        washed(s, x, y, 0, 1.1)        # an image the tide takes
    steps(s, [("Title", "What the code does."), ...])
    header(s, "Title", "Subtitle", "The keeper's line.")
```

`at(h, v)` places things in screen terms (h to the right, v down); `place_box` returns the box's
crown, where labels and badges go. Timing lives in `iso.py` (`INTRO`, `PER_STEP`, `OUTRO`).

## Rendering

`hack/illustrations.sh` writes one SVG per frame (12 fps), then the `ffmpeg` of the pinned VHS
image rasterises them with librsvg and encodes the GIF: RGB without alpha, so frames store only
the rectangles that changed, and one 128-colour palette without dithering (flat art). Fog is
updated three times a second to keep files small. Typical size: 0.3-0.8 MB per animation.
