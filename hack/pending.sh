#!/usr/bin/env bash
# Fails explicitly for targets whose implementation belongs to a later phase.
set -euo pipefail
echo "make $2: not implemented yet (planned for phase $1, see docs/design.md)" >&2
exit 1
