#!/usr/bin/env bash
# Mutates the explicitly supplied disposable loopback database. Do not use a
# developer or production database. CI provides a fresh PostgreSQL service.
set -euo pipefail

if [[ "${KEEL_WEB_SYSTEM_DISPOSABLE:-}" != "1" || -z "${KEEL_WEB_SYSTEM_TEST_DSN:-}" ]]; then
  printf '%s\n' 'A disposable loopback test database and explicit confirmation are required.' >&2
  exit 1
fi
node --input-type=module -e '
  const u = new URL(process.env.KEEL_WEB_SYSTEM_TEST_DSN);
  const params = [...u.searchParams.entries()];
  if (!["postgres:", "postgresql:"].includes(u.protocol) || u.hostname !== "127.0.0.1" ||
      !u.port || u.pathname !== "/keel_system_ci" || u.hash || params.length > 1 ||
      (params.length === 1 && (params[0][0] !== "sslmode" || params[0][1] !== "disable"))) process.exit(1);
' || { printf '%s\n' 'The test database must be the dedicated loopback keel_system_ci database.' >&2; exit 1; }

test_address="${KEEL_WEB_SYSTEM_LISTEN:-127.0.0.1:18080}"
if [[ ! "$test_address" =~ ^127\.0\.0\.1:[0-9]{1,5}$ ]]; then
  printf '%s\n' 'The test service must listen on a loopback TCP address.' >&2
  exit 1
fi
root_dir="$(cd "$(dirname "$0")/.." && pwd)"
if [[ ! -x "$root_dir/apps/web/node_modules/.bin/tsc" ]]; then
  printf '%s\n' 'Install the workbench dependencies before running the system integration test.' >&2
  exit 1
fi
"$root_dir/apps/web/node_modules/.bin/tsc" -p "$root_dir/apps/web/packages/browser-session/tsconfig.json"
test_dir="$(mktemp -d "${TMPDIR:-/tmp}/keel-system-ci.XXXXXXXX")"
server_pid=''
cleanup() {
  if [[ -n "$server_pid" ]]; then
    kill -TERM "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf -- "$test_dir"
}
trap cleanup EXIT
umask 077
openssl rand 32 > "$test_dir/jwt.key"
(
  cd "$root_dir"
  go build -o "$test_dir/server" ./cmd/keel
)
test_env=(
  "PATH=$PATH" "GIN_MODE=release"
  "KEEL_POSTGRES_DSN=$KEEL_WEB_SYSTEM_TEST_DSN"
  "KEEL_LISTEN_ADDR=$test_address"
  "KEEL_JWT_KEY_FILE=$test_dir/jwt.key"
  "KEEL_DEV_HTTP=1" "KEEL_IDENTITY_ENABLED=1"
  "KEEL_AUTHORIZATION_ENABLED=1" "KEEL_AUTHORIZATION_HTTP_ENABLED=1"
  "KEEL_ACCOUNT_ADMIN_ENABLED=1" "KEEL_ACCOUNT_ADMIN_HTTP_ENABLED=1"
  "KEEL_ORGANIZATION_ADMIN_ENABLED=1" "KEEL_ORGANIZATION_ADMIN_HTTP_ENABLED=1"
  "KEEL_AUDIT_ADMIN_ENABLED=1" "KEEL_AUDIT_ADMIN_HTTP_ENABLED=1"
  "KEEL_NAVIGATION_HTTP_ENABLED=1"
)
env -i "${test_env[@]}" "$test_dir/server" migrate-system
printf '%s' 'test-initial-password-01' | env -i "${test_env[@]}" "$test_dir/server" bootstrap-identity
env -i "${test_env[@]}" "$test_dir/server" serve > "$test_dir/server.log" 2>&1 &
server_pid=$!
ready=0
for _ in {1..100}; do
  if ! kill -0 "$server_pid" 2>/dev/null; then
    printf '%s\n' 'The disposable system test service exited during startup.' >&2
    cat "$test_dir/server.log" >&2
    exit 1
  fi
  if grep -Fq "starting foundation host on $test_address " "$test_dir/server.log" &&
     curl --fail --silent --connect-timeout 1 --max-time 1 "http://$test_address/health/ready" > /dev/null; then
    ready=1
    break
  fi
  sleep 0.2
done
if [[ "$ready" != '1' ]]; then
  printf '%s\n' 'The disposable system test service did not become ready.' >&2
  cat "$test_dir/server.log" >&2
  exit 1
fi
cd "$root_dir"
KEEL_WEB_SYSTEM_TEST_URL="http://$test_address" \
KEEL_WEB_SYSTEM_INITIAL_PASSWORD='test-initial-password-01' \
KEEL_WEB_SYSTEM_NEW_PASSWORD='test-updated-password-02' \
node --test apps/web/tests/real-system-backend.test.mjs
