#!/usr/bin/env bash
# Run in the isolated build container, never in the publisher environment.
set -euo pipefail
export GOPATH=/tmp/gopath GOCACHE=/tmp/go-cache HOME=/tmp/builder CI=true
mkdir -p "$HOME/source" /work/output
cp -R /work/source/. "$HOME/source/"
cd -- "$HOME/source"

stage() {
    local name=$1 start=$SECONDS rc=0
    shift
    printf 'release-stage %s start 0\n' "$name"
    "$@" || rc=$?
    printf 'release-stage %s %s %d\n' "$name" "$([[ $rc == 0 ]] && echo pass || echo fail)" "$((SECONDS-start))"
    return "$rc"
}

preflight() {
    local tool
    for tool in docker redis-server golangci-lint jq curl make; do
        command -v "$tool" >/dev/null || { echo "Missing tool: $tool" >&2; return 1; }
    done
    node -e 'if (+process.versions.node.split(".")[0] < 22) process.exit(1)' &&
        [[ $(pnpm --version) == 9.* ]] &&
        go -C backend list -m -mod=readonly >/dev/null &&
        redis-server --version &&
        [[ $DOCKER_HOST == tcp://docker:2376 && $DOCKER_TLS_VERIFY == 1 && -z ${DOCKER_CONTEXT:-} ]] &&
        timeout 20 docker info --format '{{.ServerVersion}}' &&
        timeout 5 bash -c 'exec 3<>/dev/tcp/postgres/5432' &&
        timeout 5 bash -c 'exec 3<>/dev/tcp/redis/6379'
}

stage preflight preflight
# Only checks overlap. Vite writes into backend/internal/web, so build after both lanes.
(
    stage frontend-install pnpm --dir frontend install --frozen-lockfile
    stage frontend-check make test-frontend
) &
frontend=$!
stage backend-unit make -C backend test-unit TEST_FLAGS='-timeout=30m' &
unit=$!
# Bash is PID 1 in the disposable candidate. On failure its exit stops the other lane.
wait -n -p finished "$frontend" "$unit"
if [[ $finished == "$frontend" ]]; then wait "$unit"; else wait "$frontend"; fi
stage backend-lint bash -c 'cd backend && golangci-lint run --timeout=30m ./...'
export SUB2API_TEST_POSTGRES_DSN='postgres://sub2api:fixture@postgres:5432/sub2api_test?sslmode=disable'
export SUB2API_TEST_REDIS_URL='redis://redis:6379/0'
export PROMPT_AUDIT_TEST_POSTGRES_DSN='postgres://sub2api:fixture@postgres:5432/sub2api_audit?sslmode=disable'
export PROMPT_AUDIT_TEST_REDIS_ADDR='redis:6379'
# The repository suite exceeds Go's default 10m package budget with fresh databases.
stage backend-integration make -C backend test-integration TEST_FLAGS='-timeout=30m'
stage frontend-build pnpm --dir frontend run build

stage package bash /work/package.sh /work/output

/work/output/sub2api-linux-amd64 -version 2>&1 | grep -F "$VERSION" | grep -F "$SOURCE_SHA"
export DATA_DIR=$(mktemp -d)
# Explicit CONFIG_FILE must already exist; let AUTO_SETUP create it in DATA_DIR.
unset CONFIG_FILE
export AUTO_SETUP=true SERVER_HOST=127.0.0.1 SERVER_PORT=18080
export DATABASE_HOST=postgres DATABASE_PORT=5432 DATABASE_USER=sub2api DATABASE_DBNAME=sub2api_smoke DATABASE_PASSWORD=fixture DATABASE_SSLMODE=disable
export REDIS_HOST=redis REDIS_PORT=6379 REDIS_DB=1 ADMIN_EMAIL=release@example.test ADMIN_PASSWORD=release-test-password
(
    cd -- "$DATA_DIR"
    exec /work/output/sub2api-linux-amd64
) >"$DATA_DIR/server.log" 2>&1 &
pid=$!
trap 'kill "$pid" 2>/dev/null || true; wait "$pid" || true' EXIT
if ! curl --noproxy '*' --retry 30 --retry-all-errors --retry-delay 1 --max-time 2 -fsS http://127.0.0.1:18080/health | jq -e '.status == "ok"'; then
    tail -n 25 "$DATA_DIR/server.log" >&2
    exit 1
fi
curl -fsS http://127.0.0.1:18080/setup/status | jq -e '.data.needs_setup == false'
curl -fsS http://127.0.0.1:18080/ | grep '<script type="module"' >/dev/null
curl -fsS http://127.0.0.1:18080/api/v1/auth/login -H 'Content-Type: application/json' \
    --data '{"email":"release@example.test","password":"release-test-password"}' | jq -e '.data.access_token | length > 0'
