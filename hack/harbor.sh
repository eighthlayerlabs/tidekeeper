#!/usr/bin/env bash
# A throwaway local Harbor for the Harbor adapter's tests (owner decision,
# 2026-12-23). Runs on the host: Harbor's installer bind-mounts host paths.
# Usage (through make): make harbor-up | harbor-down. Needs jq and the
# development image (make dev-image) on the host.
# Everything lives under tmp/harbor/ (git-ignored). Harbor images are amd64
# only; on Apple silicon Docker Desktop runs them emulated.
set -euo pipefail
cd "$(dirname "$0")/.."

VERSION=v2.16.0
# sha256 of harbor-online-installer-v2.16.0-amd64.tgz; its Sigstore bundle
# verified with cosign (identity github.com/goharbor/harbor, 2026-12-23).
SHA256=c8972341e93e0752bd840855eb008c6dccfa6d6debf6942ce809d05e8c781621
PORT=8090
HOSTNAME_=host.docker.internal # reachable from the host and from containers
dir="$PWD/tmp/harbor"
url="http://localhost:${PORT}"

info() { printf '==> %s\n' "$*" >&2; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

up() {
  mkdir -p "$dir"
  local tgz="$dir/harbor-online-installer-${VERSION}-amd64.tgz"
  [[ -f "$tgz" ]] || curl -fsSL -o "$tgz" "https://github.com/goharbor/harbor/releases/download/${VERSION}/harbor-online-installer-${VERSION}-amd64.tgz"
  echo "${SHA256}  ${tgz}" | shasum -a 256 -c - > /dev/null || die "installer checksum mismatch"
  rm -rf "$dir/harbor" && tar -xzf "$tgz" -C "$dir"
  # Harbor wants upper case, lower case and a digit.
  [[ -f "$dir/admin.password" ]] || echo "Tk$(openssl rand -hex 12)" > "$dir/admin.password"
  chmod 600 "$dir/admin.password"
  sed -e "s|^hostname: .*|hostname: ${HOSTNAME_}|" \
    -e "s|^  port: 80$|  port: ${PORT}|" \
    -e "s|^harbor_admin_password: .*|harbor_admin_password: $(cat "$dir/admin.password")|" \
    -e "s|^data_volume: .*|data_volume: ${dir}/data|" \
    "$dir/harbor/harbor.yml.tmpl" |
    awk '/^https:/{skip=1} skip && /^[a-z]/ && !/^https:/{skip=0} !skip' > "$dir/harbor/harbor.yml"
  info "installing Harbor ${VERSION} on port ${PORT} (first run pulls ~1.5 GB)"
  # install.sh may fail to start containers: Docker's syslog driver dials
  # localhost:1514, which Docker Desktop resolves to ::1, sometimes before
  # harbor-log listens. Point it at 127.0.0.1 and start again with retries.
  (cd "$dir/harbor" && DOCKER_DEFAULT_PLATFORM=linux/amd64 ./install.sh > "$dir/install.log" 2>&1) ||
    info "installer did not start every container; retrying (see tmp/harbor/install.log)"
  [[ -f "$dir/harbor/docker-compose.yml" ]] || die "install failed: see $dir/install.log"
  sed -i.bak 's|tcp://localhost:1514|tcp://127.0.0.1:1514|' "$dir/harbor/docker-compose.yml"
  local ok=0
  for _ in 1 2 3; do
    docker compose -f "$dir/harbor/docker-compose.yml" up -d >> "$dir/install.log" 2>&1 && { ok=1; break; }
    sleep 5
  done
  [[ $ok == 1 ]] || die "docker compose up failed: see $dir/install.log"
  for _ in $(seq 1 90); do
    if [[ "$(curl -fsS "$url/api/v2.0/health" 2> /dev/null | grep -c '"status":"healthy"')" -ge 1 ]]; then
      bootstrap
      info "Harbor ready: $url (admin password in tmp/harbor/admin.password)"
      return
    fi
    sleep 4
  done
  die "Harbor did not become healthy: docker compose -f $dir/harbor/docker-compose.yml ps"
}

# api calls the Harbor API as admin.
api() {
  curl -fsS -u "admin:$(cat "$dir/admin.password")" -H 'Content-Type: application/json' "$@"
}

# bootstrap creates what examples/harbor/valid/local-harbor.yaml uses: the
# private project demo, the project robot account robot$demo+tidekeeper with
# the minimum permissions (docs/auth/harbor/robot-account.md; its secret in
# tmp/harbor/robot.secret) and the demo scenario seeded by tk-seed.
bootstrap() {
  if [[ "$(curl -s -o /dev/null -w '%{http_code}' -u "admin:$(cat "$dir/admin.password")" "$url/api/v2.0/projects/demo")" != 200 ]]; then
    api -X POST "$url/api/v2.0/projects" -d '{"project_name":"demo","metadata":{"public":"false"}}'
    info "project demo created"
  fi
  if [[ ! -s "$dir/robot.secret" ]]; then
    local access='[{"resource":"repository","action":"list"},{"resource":"repository","action":"pull"},{"resource":"repository","action":"push"},{"resource":"artifact","action":"list"},{"resource":"artifact","action":"read"},{"resource":"artifact","action":"delete"},{"resource":"tag","action":"list"},{"resource":"tag","action":"delete"}]'
    api -X POST "$url/api/v2.0/robots" -d '{"name":"tidekeeper","level":"project","duration":-1,"permissions":[{"kind":"project","namespace":"demo","access":'"$access"'}]}' |
      jq -r .secret > "$dir/robot.secret"
    chmod 600 "$dir/robot.secret"
    info 'robot account robot$demo+tidekeeper created (secret in tmp/harbor/robot.secret)'
  fi
  docker run --rm --network container:nginx -e TK_SEED_USERNAME=admin -e TK_SEED_PASSWORD="$(cat "$dir/admin.password")" \
    -v "$PWD":/src -w /src tidekeeper-dev:local go run ./test/integration/seed/cmd/tk-seed -endpoint localhost:8080 >&2
}

down() {
  [[ -f "$dir/harbor/docker-compose.yml" ]] && docker compose -f "$dir/harbor/docker-compose.yml" down -v
  info "Harbor stopped (data kept in tmp/harbor/data; rm -rf tmp/harbor to start clean)"
}

case "${1:-}" in
up) up ;;
bootstrap) bootstrap ;;
down) down ;;
*) die "usage: $0 up|down|bootstrap" ;;
esac
