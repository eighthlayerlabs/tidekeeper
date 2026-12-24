# Security policy

## Reporting a vulnerability

Please report vulnerabilities **privately** through GitHub's
[private vulnerability reporting](https://github.com/eighthlayerlabs/tidekeeper/security/advisories/new)
for this repository. Do not open public issues, discussions or pull requests for security
problems.

Include the affected version, a description, reproduction steps and the impact you expect. We
aim to acknowledge reports within 5 working days and to agree on a disclosure timeline with you.

## Supported versions

Until 1.0, only the latest release receives security fixes.

## Scope notes

- tidekeeper is designed to fail closed: a report showing a path where it deletes an image that
  is in use according to its declared usage sources, or deletes with only one of the two apply
  keys, is treated as a security issue.
- Secrets must never appear in logs, reports or images; any leak is a security issue.
- `test/security` (`make test-security`, run in CI) holds a black-box test per invariant; a fix
  for a reported issue adds one.

## Disclaimer

tidekeeper is provided "AS IS"; see the Disclaimer in the [README](README.md) and sections 7 and
8 of the Apache License 2.0.
