#!/usr/bin/env bash
# Local checks do not use external databases or Nacos. Integration tests that
# require disposable services are separate, explicitly invoked checks.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
for name in KEEL_TEST_DATABASE_URL KEEL_TEST_NACOS_URL KEEL_ACTUAL_OLD_ARTIFACT KEEL_ACTUAL_NEW_ARTIFACT KEEL_WEB_SYSTEM_TEST_URL; do
  unset "$name"
done
export GOWORK=off
for module in foundation platform .; do
  printf '\nChecking Go module: %s\n' "$module"
  (cd "$root/$module" && go mod tidy -diff && go test ./... && go vet ./...)
done
printf '\nChecking local snapshots and upgrades\n'
(cd "$root" && python3 -m unittest scripts/test_release_readiness.py -v && python3 -m unittest discover -s tests/release -v)
printf '\nChecking workbench\n'
(cd "$root/apps/web" && pnpm lint && pnpm test && pnpm build)
printf '\nLocal checks passed. Optional integration and release checks remain separate.\n'
