#!/usr/bin/env python3
"""Build a deterministic npm-compatible workbench source package."""
import argparse
import gzip
import hashlib
import io
import json
import pathlib
import posixpath
import re
import tarfile

ROOT = pathlib.Path(__file__).resolve().parent.parent
WEB = ROOT / "apps/web"


def build(destination):
    manifest = json.loads((WEB / "release/package.json").read_text())
    compatibility = manifest["keelCompatibility"]
    for name in ("foundation", "platform"):
        if not re.search(rf"(?m)^\s*github\.com/nexxus-io/keel/{name}\s+{re.escape(compatibility[name])}\s*$", (ROOT / "go.mod").read_text()):
            raise ValueError(f"{name} compatibility differs from root go.mod")
    session = WEB / "packages/browser-session"
    if json.loads((session / "package.json").read_text())["version"] != compatibility["browserSession"]:
        raise ValueError("browser session compatibility differs from source package")
    files = {
        "package.json": (json.dumps(manifest, indent=2) + "\n").encode(),
        "README.md": (WEB / "release/README.md").read_bytes(),
        "LICENSE": (ROOT / "LICENSE").read_bytes(),
        "NOTICE": (ROOT / "NOTICE").read_bytes(),
        "THIRD_PARTY_NOTICES.md": (ROOT / "THIRD_PARTY_NOTICES.md").read_bytes(),
        "TEMPLATE-LICENSE": (WEB / "LICENSE").read_bytes(),
        "src/browser-session/index.ts": (session / "src/index.ts").read_bytes(),
    }
    for path in sorted((WEB / "src").rglob("*")):
        if not path.is_file() or path.name == "main.tsx":
            continue
        relative = path.relative_to(WEB).as_posix()
        data = path.read_bytes()
        if path.suffix in (".ts", ".tsx"):
            source = data.decode()
            def rewrite(match):
                target = posixpath.relpath("src/" + match[2], posixpath.dirname(relative))
                return match[1] + (target if target.startswith(".") else "./" + target) + match[1]
            source = re.sub(r'(["\x27])@/([^"\x27]+)\1', rewrite, source)
            if relative == "src/auth/session.ts":
                source = 'export * from "../browser-session/index";\n'
            data = source.encode()
        if relative == "src/index.css":
            data += b'\n@source "./";\n'
        files[relative] = data
    if destination.exists() and any(destination.iterdir()):
        raise ValueError("destination must be empty; use a separate directory for each release")
    destination.mkdir(parents=True, exist_ok=True)
    artifact = destination / f"keel-web-{manifest['version']}.tgz"
    if artifact.exists():
        raise ValueError("artifact already exists; use an empty directory")
    with artifact.open("xb") as output, gzip.GzipFile(filename="", mode="wb", fileobj=output, mtime=0) as zipped:
        with tarfile.open(fileobj=zipped, mode="w", format=tarfile.PAX_FORMAT) as archive:
            for name, contents in sorted(files.items()):
                entry = tarfile.TarInfo("package/" + name)
                entry.size = len(contents)
                entry.mode = 0o644
                archive.addfile(entry, io.BytesIO(contents))
    digest = hashlib.sha256(artifact.read_bytes()).hexdigest()
    (destination / "SHA256SUMS").write_text(f"{digest}  {artifact.name}\n")
    print(artifact)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("destination", type=pathlib.Path)
    build(parser.parse_args().destination)
