#!/usr/bin/env bash
# Validate a candidate before its remote Go tags exist.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
version="$(python3 -c 'import json; print("v"+json.load(open("apps/web/release/package.json"))["version"])')"
python3 scripts/check-release-readiness.py --version "$version"
temp="$(mktemp -d)"
trap 'chmod -R u+w "$temp" 2>/dev/null || true; rm -rf "$temp"' EXIT
python3 scripts/build-local-foundation.py "$temp/modules" --version "$version" --candidate
shared="$(go env GOMODCACHE)/cache/download"
upstream="$(go env GOPROXY)"
export GOWORK=off GOTOOLCHAIN=local GOFLAGS=-modcacherw GONOPROXY=none GONOSUMDB=github.com/nexxus-io/keel GOMODCACHE="$temp/cache"
export GOPROXY="file://$temp/modules/proxy,file://$shared,$upstream"
scripts/check-foundation.sh
# Use the same temporary candidate proxy as the compatibility tests. Install
# the scanner separately so the application module graph and locks stay intact.
GOBIN="$temp/tools" go install golang.org/x/vuln/cmd/govulncheck@v1.10.0
for module in foundation platform .; do
  printf '\nScanning Go module: %s\n' "$module"
  (cd "$root/$module" && "$temp/tools/govulncheck" -show verbose ./...)
done
(cd "$root/apps/web" && pnpm audit --audit-level low --registry=https://registry.npmjs.org)
for example in base-consumer system-consumer; do
  go -C "examples/$example" mod tidy -diff
  go -C "examples/$example" test ./...
  go -C "examples/$example" vet ./...
done
python3 scripts/pack-keel-web.py "$temp/web"
scripts/verify-keel-web.sh "$temp/web/keel-web-${version#v}.tgz"
