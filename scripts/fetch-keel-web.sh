#!/usr/bin/env bash
# Obtain a versioned private artifact from the matching immutable Git tag.
set -euo pipefail
if [[ $# != 2 ]]; then
  echo "Usage: $0 <npm-version> <destination-directory>" >&2
  exit 2
fi
version="$1"
destination="$(python3 -c 'import pathlib,sys;print(pathlib.Path(sys.argv[1]).resolve())' "$2")"
tag="web/v$version"
temp="$(mktemp -d)"
trap 'rm -rf "$temp"' EXIT
git clone --depth 1 --branch "$tag" "https://github.com/nexxus-io/keel.git" "$temp/keel"
actual="$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["version"])' "$temp/keel/apps/web/release/package.json")"
if [[ "$actual" != "$version" ]]; then
  echo "Tag package version mismatch: $actual" >&2
  exit 1
fi
python3 "$temp/keel/scripts/pack-keel-web.py" "$destination"
