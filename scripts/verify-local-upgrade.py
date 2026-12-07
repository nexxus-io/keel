#!/usr/bin/env python3
"""Exercise two actual local snapshots in two isolated consumer projects."""

import argparse
import hashlib
import json
import os
import pathlib
import re
import subprocess
import tempfile

MODULE_ROOT = "github.com/nexxus-io/keel"


def inspect(path):
    path = path.resolve(strict=True)
    listed = set()
    for line in (path / "SHA256SUMS").read_text(encoding="utf-8").splitlines():
        digest, name = line.split("  ", 1)
        relative = pathlib.PurePosixPath(name)
        if not re.fullmatch(r"[0-9a-f]{64}", digest) or relative.is_absolute() or ".." in relative.parts or name in listed:
            raise ValueError("invalid checksum manifest")
        target = path.joinpath(*relative.parts)
        if target.is_symlink() or not target.is_file() or not target.resolve().is_relative_to(path):
            raise ValueError("invalid artifact path")
        if hashlib.sha256(target.read_bytes()).hexdigest() != digest:
            raise ValueError("artifact checksum mismatch")
        listed.add(name)
    versions = []
    for name in ("foundation", "platform"):
        folder = path / "proxy" / MODULE_ROOT / name / "@v"
        info_files = list(folder.glob("*.info"))
        if len(info_files) != 1:
            raise ValueError("expected exactly one version for each module")
        version = json.loads(info_files[0].read_text(encoding="utf-8"))["Version"]
        if not re.fullmatch(r"v0\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-dev\.(0|[1-9][0-9]*)", version):
            raise ValueError("not a local development version")
        for suffix in (".info", ".mod", ".zip"):
            if f"proxy/{MODULE_ROOT}/{name}/@v/{version}{suffix}" not in listed:
                raise ValueError("module artifact is not covered by the checksum manifest")
        versions.append(version)
    if versions[0] != versions[1]:
        raise ValueError("foundation and platform versions do not match")
    return path, versions[0]


def call(args, cwd, env):
    result = subprocess.run(args, cwd=cwd, env=env, text=True, capture_output=True)
    if result.returncode:
        raise RuntimeError(f"{args!r} failed:\n{result.stderr}")
    return result.stdout.strip()


def verify(old, new):
    old, old_version = inspect(old)
    new, new_version = inspect(new)
    if old_version == new_version:
        raise ValueError("snapshots must have different versions")
    with tempfile.TemporaryDirectory(prefix="keel-actual-upgrade-") as directory:
        temporary = pathlib.Path(directory)
        default_proxy = call(["go", "env", "GOPROXY"], temporary, os.environ.copy())
        cache = pathlib.Path(call(["go", "env", "GOMODCACHE"], temporary, os.environ.copy())) / "cache/download"
        env = os.environ.copy()
        env.update({"GOWORK": "off", "GOTOOLCHAIN": "local", "GOPRIVATE": "", "GONOPROXY": "", "GOSUMDB": "off", "GOMODCACHE": str(temporary / "cache"), "GOPROXY": ",".join([(new / "proxy").as_uri(), (old / "proxy").as_uri(), cache.as_uri(), default_proxy])})
        source = 'package main\nimport ("fmt"; "github.com/nexxus-io/keel/foundation/module"; "github.com/nexxus-io/keel/platform/identity")\nfunc main(){ var m module.Module; fmt.Printf("%T %T\\n",m,identity.Principal{}) }\n'
        projects = [temporary / "alpha", temporary / "beta"]
        for project in projects:
            project.mkdir()
            (project / "go.mod").write_text("module example.com/" + project.name + "\n\ngo 1.26.4\n", encoding="utf-8")
            (project / "main.go").write_text(source, encoding="utf-8")
            call(["go", "get", MODULE_ROOT + "/foundation@" + old_version, MODULE_ROOT + "/platform@" + old_version], project, env)
            call(["go", "mod", "tidy"], project, env)
            call(["go", "run", "."], project, env)
        call(["go", "get", MODULE_ROOT + "/foundation@" + new_version, MODULE_ROOT + "/platform@" + new_version], projects[0], env)
        for project, expected in zip(projects, (new_version, old_version)):
            call(["go", "mod", "tidy"], project, env)
            call(["go", "run", "."], project, env)
            for name in ("foundation", "platform"):
                selected = call(["go", "list", "-m", "-f", "{{.Version}}", MODULE_ROOT + "/" + name], project, env)
                if selected != expected:
                    raise RuntimeError(f"{project.name}: selected unexpected {name} version")
            if (project / "main.go").read_text(encoding="utf-8") != source:
                raise RuntimeError("consumer business source changed")
    print(f"Verified actual snapshots: alpha {old_version} -> {new_version}; beta remains {old_version}.")
    print("This checks dependency selection and compilation, not database or permission compatibility.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("old", type=pathlib.Path)
    parser.add_argument("new", type=pathlib.Path)
    args = parser.parse_args()
    try:
        verify(args.old, args.new)
    except (ValueError, OSError, KeyError, RuntimeError) as error:
        parser.exit(1, f"Local upgrade verification failed: {error}\n")
