#!/usr/bin/env bash
# Build every binary for every platform and print a size table.
source "$(dirname "$0")/lib.sh"
require_dev
"$(dirname "$0")/build.sh" --all
printf '| Binary | Platform | Size (bytes) |\n|---|---|---|\n'
find bin -type f | sort | while read -r f; do
  printf '| %s | %s | %s |\n' "$(basename "$f")" "$(basename "$(dirname "$f")")" "$(stat -c %s "$f")"
done
