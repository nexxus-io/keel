#!/usr/bin/env python3
"""Check known local-development blockers; this is not a release approval."""

import argparse
import json
import pathlib
import re
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
MODULE_ROOT = "github.com/nexxus-io/keel"
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--backend", action="store_true", help="check Go module publication only")
parser.add_argument("--version", help="require the specified paired release version")
args = parser.parse_args()
if args.version and not re.fullmatch(r"v[01]\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-(?:dev|rc)\.(0|[1-9][0-9]*))?", args.version):
    parser.error("expected a v0 or v1 semantic version, optionally with dev or rc suffix")
issues = []

for name in (".", "foundation", "platform"):
    result = subprocess.run(
        ["go", "mod", "edit", "-json"], cwd=ROOT / name,
        text=True, capture_output=True, check=False,
    )
    if result.returncode:
        issues.append(f"{name}: cannot inspect go.mod")
        continue
    manifest = json.loads(result.stdout)
    module_path = manifest["Module"]["Path"]
    if module_path.startswith("example.invalid/"):
        issues.append(f"{name}: module path is a placeholder")
    if args.version:
        expected_path = MODULE_ROOT if name == "." else f"{MODULE_ROOT}/{name}"
        if module_path != expected_path:
            issues.append(f"{name}: expected module path {expected_path}")
        required = {dep["Path"]: dep["Version"] for dep in manifest.get("Require", [])}
        expected = ("foundation", "platform") if name == "." else ("foundation",) if name == "platform" else ()
        for dependency in expected:
            path = f"{MODULE_ROOT}/{dependency}"
            if required.get(path) != args.version:
                issues.append(f"{name}: expected {path} at {args.version}")
    for dependency in manifest.get("Require", []):
        if dependency["Path"].startswith("example.invalid/"):
            issues.append(f"{name}: dependency path is a placeholder: {dependency['Path']}")
        if dependency["Path"].startswith("github.com/nexxus-io/keel/") and dependency.get("Version") == "v0.0.0":
            issues.append(f"{name}: unreleased placeholder version for {dependency['Path']}")
    for replacement in manifest.get("Replace", []):
        target = replacement["New"]["Path"]
        if name == "." and replacement["Old"]["Path"] in (
            f"{MODULE_ROOT}/foundation", f"{MODULE_ROOT}/platform"
        ) and target == "./" + replacement["Old"]["Path"].rsplit("/", 1)[-1] and not replacement["New"].get("Version"):
            continue
        if not replacement["New"].get("Version"):
            issues.append(f"{name}: local replacement for {replacement['Old']['Path']}")
        else:
            issues.append(f"{name}: version replacement for {replacement['Old']['Path']}")

if not args.backend:
    for label, path in (
        ("keel-web", ROOT / "apps/web/release/package.json"),
        ("browser-session", ROOT / "apps/web/packages/browser-session/package.json"),
    ):
        try:
            package = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, ValueError):
            issues.append(f"{label}: cannot inspect package manifest")
            continue
        if label == "keel-web" and package.get("private") is not False:
            issues.append(f"{label}: package is private or publication is not enabled")
        if package.get("license") != "Apache-2.0":
            issues.append(f"{label}: license is not specified as Apache-2.0")
        if label == "keel-web" and args.version:
            compatibility = package.get("keelCompatibility", {})
            for name in ("foundation", "platform"):
                if compatibility.get(name) != args.version:
                    issues.append(f"{label}: {name} compatibility differs from release version")
            if package.get("version") != args.version.removeprefix("v"):
                issues.append(f"{label}: npm version differs from release version")

if issues:
    print("Known release blockers:")
    for issue in issues:
        print(f"- {issue}")
    sys.exit(1)

print("No configured local-development blockers found.")
print("Release still requires compatibility, security, migration and artifact verification.")
