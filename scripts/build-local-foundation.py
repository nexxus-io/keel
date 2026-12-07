#!/usr/bin/env python3
"""Build an explicitly non-production, local-only Go module proxy snapshot."""

import argparse
import hashlib
import json
import pathlib
import re
import shutil
import subprocess
import tempfile
import zipfile

ROOT = pathlib.Path(__file__).resolve().parent.parent
MODULE_ROOT = "github.com/nexxus-io/keel"


def build(destination: pathlib.Path, version: str, candidate: bool = False) -> None:
    development = r"v0\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-dev\.(0|[1-9][0-9]*)"
    release = r"v[01]\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-(?:dev|rc)\.(0|[1-9][0-9]*))?"
    if not re.fullmatch(release if candidate else development, version):
        raise ValueError("version must be a local development version such as v0.1.0-dev.1")
    destination = destination.absolute()
    if destination.exists() or destination.is_symlink():
        raise ValueError("destination already exists; select a new empty destination")
    if not destination.parent.is_dir():
        raise ValueError("destination parent must already exist")

    with tempfile.TemporaryDirectory(prefix="keel-local-release-", dir=destination.parent) as temporary:
        stage = pathlib.Path(temporary)
        proxy = stage / "proxy"
        snapshots = stage / "snapshots"
        snapshots.mkdir()
        for name in ("foundation", "platform"):
            source = ROOT / name
            snapshot = snapshots / name
            shutil.copytree(source, snapshot, symlinks=True, ignore=shutil.ignore_patterns(".git", "__pycache__", ".DS_Store"))
            for item in snapshot.rglob("*"):
                if item.is_symlink():
                    raise ValueError(f"symlink in module snapshot: {item.relative_to(snapshot)}")
            if name == "platform":
                subprocess.run(["go", "mod", "edit", "-dropreplace=" + MODULE_ROOT + "/foundation", "-require=" + MODULE_ROOT + "/foundation@" + version], cwd=snapshot, check=True)
            module = MODULE_ROOT + "/" + name
            version_dir = proxy / module / "@v"
            version_dir.mkdir(parents=True)
            mod = (snapshot / "go.mod").read_bytes()
            (version_dir / (version + ".mod")).write_bytes(mod)
            # Local snapshots have no Git commit timestamp. Use a documented
            # synthetic timestamp so repeated builds of identical input agree.
            (version_dir / (version + ".info")).write_text(json.dumps({"Version": version, "Time": "2000-01-01T00:00:00Z"}) + "\n", encoding="utf-8")
            (version_dir / "list").write_text(version + "\n", encoding="utf-8")
            with zipfile.ZipFile(version_dir / (version + ".zip"), "w", compression=zipfile.ZIP_DEFLATED) as archive:
                for path in sorted(snapshot.rglob("*")):
                    if path.is_file():
                        entry = zipfile.ZipInfo(module + "@" + version + "/" + path.relative_to(snapshot).as_posix(), date_time=(1980, 1, 1, 0, 0, 0))
                        entry.create_system = 3
                        entry.external_attr = 0o100644 << 16
                        entry.compress_type = zipfile.ZIP_DEFLATED
                        archive.writestr(entry, path.read_bytes())
        operations = stage / "operations"
        operations.mkdir()
        shutil.copyfile(ROOT / "deploy/postgres/README.md", operations / "README.md")
        hashes = []
        for artifact in sorted([*proxy.rglob("*"), *operations.rglob("*")]):
            if artifact.is_file():
                hashes.append(hashlib.sha256(artifact.read_bytes()).hexdigest() + "  " + artifact.relative_to(stage).as_posix())
        (stage / "SHA256SUMS").write_text("\n".join(hashes) + "\n", encoding="utf-8")
        (stage / "README.txt").write_text("Local development snapshot only. Not a production release.\nVersion: " + version + "\nModule path: " + MODULE_ROOT + "\nProxy timestamp is synthetic, not a release date.\n", encoding="utf-8")
        shutil.rmtree(snapshots)
        stage.rename(destination)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("destination", type=pathlib.Path)
    parser.add_argument("--version", required=True)
    parser.add_argument("--candidate", action="store_true", help="stage a version for local pre-release validation")
    args = parser.parse_args()
    try:
        build(args.destination, args.version, args.candidate)
    except (ValueError, OSError, subprocess.CalledProcessError) as error:
        parser.exit(1, f"Cannot build local snapshot: {error}\n")
    print(f"Built local-only snapshot at {args.destination}")
