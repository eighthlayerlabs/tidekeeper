#!/usr/bin/env bash
# make validate-config: validate every example with the built binaries.
# Valid examples must exit 0; invalid ones must exit with the code in their
# "# expect-exit:" header. Secrets are dummy values exported here.
source "$(dirname "$0")/lib.sh"
require_dev

export REGISTRY_PASSWORD=dummy-password REGISTRY_TOKEN=dummy-token AZURE_CLIENT_SECRET=dummy-secret \
  CLUSTER_TOKEN=dummy-cluster-token OVH_REGISTRY_PASSWORD=dummy-ovh-password
platform="$(go env GOOS)_$(go env GOARCH)"
"$(dirname "$0")/build.sh" all >/dev/null
"$(dirname "$0")/build.sh" oci >/dev/null
"$(dirname "$0")/build.sh" acr >/dev/null
all="bin/$platform/tidekeeper"
oci="bin/$platform/tidekeeper-oci"
acr="bin/$platform/tidekeeper-acr"

fail=0
# check BINARY FILE EXPECTED_EXIT
check() {
  local out code
  out="$("$1" validate --config "$2" 2>&1)" && code=0 || code=$?
  if [[ "$code" == "$3" ]]; then
    printf 'ok    %-4s %s (%s)\n' "$code" "$2" "$(basename "$1")"
  else
    printf 'FAIL  %-4s %s (%s, want %s)\n%s\n' "$code" "$2" "$(basename "$1")" "$3" "$out"
    fail=1
  fi
}

for f in examples/*/valid/*.yaml examples/*/complete.yaml examples/use-cases/*.yaml; do check "$all" "$f" 0; done
for f in examples/oci/valid/*.yaml examples/oci/complete.yaml examples/use-cases/*.yaml; do check "$oci" "$f" 0; done
for f in examples/acr/valid/*.yaml examples/acr/complete.yaml; do check "$acr" "$f" 0; done
for f in examples/acr/invalid/*.yaml; do check "$acr" "$f" "$(sed -n 's/^# expect-exit: //p' "$f")"; done
for f in examples/*/invalid/*.yaml; do
  check "$all" "$f" "$(sed -n 's/^# expect-exit: //p' "$f")"
done
# A provider binary must refuse another provider's configuration (phase 3).
check "$oci" examples/acr/valid/workload-identity.yaml 30
check "$acr" examples/oci/valid/basic.yaml 30
exit $fail
