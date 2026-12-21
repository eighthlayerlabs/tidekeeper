## What and why

<!-- One or two sentences. Link the issue if there is one. -->

## How it was tested

<!-- Commands run (make test-unit, make test-integration, ...) and results. -->

## Safety

- [ ] Cannot cause deletion of an in-use image with `protectInUse` enabled
- [ ] Cannot delete without both apply keys
- [ ] No secrets in logs, reports, fixtures or examples

## Dependencies

- [ ] This PR adds **no** new direct dependency
- [ ] This PR adds a direct dependency, and `docs/dependencies.md` has its full entry
- [ ] `make deps` passes and `docs/deps-report.md` is updated

## Checklist

- [ ] Conventional Commit title; every commit signed off (`git commit -s`)
- [ ] Tests added or updated; docs and examples updated
