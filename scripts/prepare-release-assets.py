#!/usr/bin/env python3
"""Collect immutable tagged Go artifacts plus the versioned web package."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parent.parent
MODULE_ROOT = "github.com/nexxus-io/keel"


def main(destination, version, commit):
    web = json.loads((ROOT / "apps/web/release/package.json").read_text())
    if version != "v" + web["version"]:
        raise ValueError("release tag differs from web version")
    destination.mkdir(parents=True, exist_ok=True)
    if any(destination.iterdir()):
        raise ValueError("release asset directory must be empty")
    expected = {}
    for line in (ROOT / "examples/system-consumer/go.sum").read_text().splitlines():
        module, dependency_version, checksum = line.split()
        expected[(module, dependency_version)] = checksum
    records = []
    with tempfile.TemporaryDirectory(prefix="keel-remote-release-") as temporary:
        env = dict(os.environ, GOWORK="off", GOMODCACHE=temporary,
                   GOPROXY="direct", GONOPROXY="none",
                   GONOSUMDB=MODULE_ROOT, GOPRIVATE="")
        for name in ("foundation", "platform"):
            module = f"{MODULE_ROOT}/{name}"
            info = json.loads(subprocess.check_output(
                ["go", "mod", "download", "-json", f"{module}@{version}"],
                cwd=ROOT, env=env, text=True))
            if info.get("Origin", {}).get("Hash") != commit:
                raise ValueError(f"{module} remote tag does not match release commit")
            for field, suffix, lookup in (("Sum", "zip", version), ("GoModSum", "mod", version + "/go.mod")):
                if info[field] != expected.get((module, lookup)):
                    raise ValueError(f"{module} {field} differs from tested consumer lock")
            for field, suffix in (("Zip", "zip"), ("GoMod", "mod"), ("Info", "info")):
                shutil.copyfile(info[field], destination / f"{name}-{version}.{suffix}")
            records.append({"module": module, "version": version,
                            "sum": info["Sum"], "goModSum": info["GoModSum"]})
        package_dir = Path(temporary) / "web"
        subprocess.run(["python3", str(ROOT / "scripts/pack-keel-web.py"), str(package_dir)], check=True)
        shutil.copyfile(package_dir / f"keel-web-{web['version']}.tgz",
                        destination / f"keel-web-{web['version']}.tgz")
    with zipfile.ZipFile(destination / f"keel-contracts-{version}.zip", "w", zipfile.ZIP_DEFLATED) as archive:
        for path in sorted((ROOT / "contracts").rglob("*")):
            if path.is_file():
                archive.write(path, path.relative_to(ROOT))
        for name in ("LICENSE", "NOTICE", "THIRD_PARTY_NOTICES.md", "deploy/postgres/README.md"):
            archive.write(ROOT / name, name)
    manifest = {"version": version, "edition": web["keelCompatibility"]["edition"],
                "commit": commit, "goModules": records,
                "web": {"name": web["name"], "version": web["version"],
                        "compatibility": web["keelCompatibility"]}}
    (destination / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
    hashes = [f"{hashlib.sha256(path.read_bytes()).hexdigest()}  {path.name}"
              for path in sorted(destination.iterdir()) if path.is_file()]
    (destination / "SHA256SUMS").write_text("\n".join(hashes) + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("destination", type=Path)
    parser.add_argument("--version", required=True)
    parser.add_argument("--commit", required=True)
    args = parser.parse_args()
    main(args.destination, args.version, args.commit)
