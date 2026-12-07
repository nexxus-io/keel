#!/usr/bin/env bash
set -euo pipefail
if [[ $# -lt 1 || $# -gt 2 ]]; then
  echo "Usage: $0 <current.tgz> [previous.tgz]" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd)"
artifact_path() {
  python3 -c 'import pathlib,sys;print(pathlib.Path(sys.argv[1]).resolve(strict=True))' "$1"
}
artifact_version() {
  python3 -c 'import json,sys,tarfile; print(json.load(tarfile.open(sys.argv[1]).extractfile("package/package.json"))["version"])' "$1"
}
current="$(artifact_path "$1")"
temp="$(mktemp -d)"
trap 'rm -rf "$temp"' EXIT

install_and_build() {
  local directory="$1" artifact="$2"
  (
    cd "$directory"
    pnpm add --save-exact "file:$artifact"
    pnpm build
    # The business fixture uses a class absent from framework sources.
    grep -Eq '\.mt-17([:{])' dist/assets/*.css
    cmp src/main.tsx "$root/examples/web-consumer/src/main.tsx"
  )
}
check_version() {
  local directory="$1" artifact="$2"
  local expected actual
  expected="$(artifact_version "$artifact")"
  actual="$(node -p "require(process.argv[1]).version" "$directory/node_modules/@nexxus-io/keel-web/package.json")"
  [[ "$actual" == "$expected" ]]
  printf '%s uses %s\n' "$(basename "$directory")" "$actual"
}
mkdir "$temp/project-a"
cp -R "$root/examples/web-consumer/." "$temp/project-a/"
if [[ $# == 1 ]]; then
  install_and_build "$temp/project-a" "$current"
  check_version "$temp/project-a" "$current"
  (cd "$temp/project-a" && pnpm audit --prod --audit-level low --registry=https://registry.npmjs.org)
  exit
fi
previous="$(artifact_path "$2")"
[[ "$(artifact_version "$current")" != "$(artifact_version "$previous")" ]]
mkdir "$temp/project-b"
cp -R "$root/examples/web-consumer/." "$temp/project-b/"
install_and_build "$temp/project-a" "$previous"
install_and_build "$temp/project-b" "$previous"
install_and_build "$temp/project-a" "$current"
check_version "$temp/project-a" "$current"
check_version "$temp/project-b" "$previous"
install_and_build "$temp/project-b" "$current"
check_version "$temp/project-b" "$current"
