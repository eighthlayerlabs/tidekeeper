# Documentation recordings

Every terminal GIF in the documentation is recorded from a script in this folder against the
local `registry:3` (and kind, for `push`). Nothing is drawn by hand: when the output of
tidekeeper changes, re-record and the GIFs follow.

```sh
make dev-image registry-up kind-up   # kind only for push
make demos                           # every GIF into docs/assets/demos/
make demos DEMO=apply                # just one
```

| Script | GIF | Used in |
|---|---|---|
| `quickstart.tape` | an old image production still runs survives the plan | `README.md` |
| `validate.tape` | a typo and a reckless rule, both stopped offline | `docs/guides/getting-started.md` |
| `explain.tape` | every effective setting and where it came from | `docs/guides/getting-started.md` |
| `apply.tape` | two keys, a reviewed plan and a rollback during review | `docs/guides/apply.md` |
| `push.tape` | a cleaner that never sees the cluster | `docs/guides/cluster-access.md` |
| `ci.tape` | what the pull request job runs, and the Markdown plan it posts | `docs/guides/ci.md` |

## House style

- **Palette** from `docs/assets/BRIEF.md`: navy sea `#0b1f3a`, sky blues for the prompt and
  the cube, sand `#fde68a` for the cursor, the tide mark and the narrator. No alarm reds.
- **Window**: JetBrains Mono 15, 1500x820, rounded window with a darker margin.
- **The keeper** narrates in sand italics (`say` in `env.sh`): calm, dry, a little nautical.
  One idea per line, short enough to read twice. It explains why, never repeats the output.
  The voice is confident about safety and gently amused by recklessness: "Old is a reason. In
  use is a veto." Avoid jokes about deleting things; tidekeeper is about keeping them.
- **Real commands, real output.** Narration and setup are typed hidden; everything the viewer
  sees typed is a command they can run. Helpers never fake results.
- **Every recording ends with the tide mark** (`tidemark`): the logo's cube, the dashed line,
  the sea, the tagline.
- **Fresh harbor**: `env.sh` re-seeds the registry and resets the usage snapshots, so each
  recording starts from the same state and they can run in any order.

## Files

- `style.tape`: shared VHS settings and the theme.
- `env.sh`: sourced hidden at the start of each recording (prompt, `say`, `tidemark`, reset).
- `harbor/`: the configurations shown on screen and the kind manifest for `push`.
- `hack/demos.sh`: builds the binaries, seeds the registry, writes usage snapshots with the
  real digests, then runs VHS (pinned by digest) once per script.
