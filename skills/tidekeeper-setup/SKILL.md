---
name: tidekeeper-setup
description: Interview someone, step by step, to install and configure tidekeeper (container registry retention that never deletes images in use) and produce a validated configuration plus its setup steps. Use when the user wants to set up, install or configure tidekeeper, or asks how to clean up a registry safely with it.
---

# Set up tidekeeper

Lead an interview, one question at a time, and end with a configuration written by
`tidekeeper-init` from an answer file. Never handle secret values, never run `apply` or `run`.

## Before asking

Read these, in the repository or at <https://github.com/eighthlayerlabs/tidekeeper>:

- `docs/guides/concepts.md`: rules, safeguards, usage protection, dry run.
- `docs/guides/init.md`: the answer file format. That format is your output.
- `README.md`, "Providers": which providers are experimental (not validated against the real
  service). Say so when the user picks one.

## Interview

Ask one thing at a time. Offer a recommended answer with a short reason, and accept "not sure":
then pick the safer option and say which.

1. **Provider and registry.** Which registry service, its endpoint, which repositories. GHCR,
   Docker Hub and GAR need an explicit repository list.
2. **Authentication.** Hand over to the `tidekeeper-auth` skill's questions, or follow
   `docs/auth/<provider>/` directly. Prefer the provider's preferred type. A discouraged type
   needs a reason the user states in their own words.
3. **Retention intent.** Use the `tidekeeper-rules` skill's questions. Each answer must map to
   `delete` or `keep` in the answer file. There must be at least one delete criterion.
4. **Where images run.** If tidekeeper runs inside the cluster that pulls these images, name that
   cluster (`inCluster: true`). Otherwise ask for the honest reason other consumers are
   acceptable, and warn that images in use outside are not protected.
5. **Safeguards.** Propose `minAge: 7d`, `minKeep: 3`, `maxDeletePercent: 50`. Explain each in one
   line.
6. **How it will run.** Kubernetes CronJob (the default: leave `schedule` empty) or a long-lived
   process (`schedule` with a cron expression).

## Produce

1. Write the answer file (for example `tidekeeper.answers.yaml`) and show it.
2. Run `tidekeeper-init -answers tidekeeper.answers.yaml -output tidekeeper.yaml`. With the
   all-in-one binary, run `tidekeeper init` with the same flags. In a clone without binaries, run
   `go run ./cmd/tidekeeper-init` with the same flags. If it reports failing checks, fix the
   answers and run it again; never edit around a validation failure.
3. Walk the user through `tidekeeper.setup.md`: the identity to create, the permissions, and the
   secrets to provide. The user creates secrets themselves.
4. Suggest the read-only checks: `<binary> validate`, `<binary> preflight`, and
   `<binary> plan --output-format table`. Explain that a new configuration is a dry run, and that
   deleting needs both `dryRun: false` and `--apply`/`TIDEKEEPER_APPLY=true`, which only the
   user turns on after reviewing a plan (`docs/guides/apply.md`).

Show the disclaimer before producing files: tidekeeper is provided "AS IS", without warranties
(Apache License 2.0, sections 7 and 8); always review a plan before applying it.

An example answer file for a typical case is in `examples/`.
