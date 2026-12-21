#!/usr/bin/env bash
# Coverage per module with the thresholds of ADR 0019.
source "$(dirname "$0")/lib.sh"
require_dev

GLOBAL_MIN=70
CORE_MIN=85
CORE_PKGS='/internal/(core|config|policy|decision|validate|authz|apply)$'

profiles=()
for m in $(modules); do
  out="$(mktemp)"
  (cd "$m" && go test -count=1 -covermode=atomic -coverprofile="$out" ./... > /dev/null)
  profiles+=("$out")
done

# Merge profiles: one mode line, then every block.
merged=coverage.out
echo "mode: atomic" > "$merged"
for p in "${profiles[@]}"; do tail -n +2 "$p" >> "$merged"; done

go tool cover -func="$merged" | tail -n 1
total="$(go tool cover -func="$merged" | awk '/^total:/ {sub("%","",$3); print $3}')"
fail=0
awk -v t="$total" -v min="$GLOBAL_MIN" 'BEGIN { exit !(t+0 >= min) }' || { echo "global coverage ${total}% < ${GLOBAL_MIN}%"; fail=1; }

# Per-package check for core packages that exist.
while read -r pkg pct; do
  if [[ "$pkg" =~ $CORE_PKGS ]]; then
    awk -v t="$pct" -v min="$CORE_MIN" 'BEGIN { exit !(t+0 >= min) }' || { echo "${pkg} coverage ${pct}% < ${CORE_MIN}%"; fail=1; }
  fi
done < <(go test -count=1 -cover ./... 2>/dev/null | awk '/coverage:/ {for(i=1;i<=NF;i++) if($i=="coverage:") {gsub("%","",$(i+1)); print $2, $(i+1)}}')
exit $fail
