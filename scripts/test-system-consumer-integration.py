#!/usr/bin/env python3
"""Mutate only the explicitly selected disposable loopback test database."""

import json
import importlib.util
import os
import pathlib
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

root = pathlib.Path(__file__).resolve().parent.parent
dsn = os.environ.get("KEEL_CONSUMER_TEST_DSN", "")
parsed = urllib.parse.urlsplit(dsn)
parameters = urllib.parse.parse_qsl(parsed.query, keep_blank_values=True)
if (os.environ.get("KEEL_CONSUMER_TEST_DISPOSABLE") != "1"
        or parsed.scheme not in ("postgres", "postgresql")
        or parsed.hostname != "127.0.0.1" or not parsed.port
        or parsed.path != "/keel_consumer_ci" or parsed.fragment
        or parameters not in ([], [("sslmode", "disable")])):
    raise SystemExit("A dedicated disposable loopback keel_consumer_ci database is required")

# Refuse to use another program's listener. The example is loopback-only.
with socket.socket() as sock:
    sock.bind(("127.0.0.1", 18082))

with tempfile.TemporaryDirectory(prefix="keel-consumer-integration-") as directory:
    tmp = pathlib.Path(directory)
    selected = os.environ.get("KEEL_CONSUMER_TEST_ARTIFACT")
    artifact = pathlib.Path(selected).resolve(strict=True) if selected else tmp / "artifact"
    if not selected:
        subprocess.run(["python3", str(root / "scripts/build-local-foundation.py"), str(artifact), "--version", "v0.1.0-dev.3"], check=True)
    spec = importlib.util.spec_from_file_location("keel_snapshot_verifier", root / "scripts/verify-local-upgrade.py")
    verifier = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(verifier)
    _, version = verifier.inspect(artifact)
    example = tmp / "example"
    shutil.copytree(root / "examples/system-consumer", example)
    (example / "go.sum").unlink(missing_ok=True)
    key = tmp / "key"
    key.write_bytes(os.urandom(32))
    key.chmod(0o600)
    config = tmp / "config.json"
    config.write_text(json.dumps({"postgres": [{"name": "main", "dsn": dsn}]}), encoding="utf-8")
    config.chmod(0o600)
    env = {name: value for name, value in os.environ.items() if not name.startswith("EXAMPLE_")}
    fallback = subprocess.check_output(["go", "env", "GOPROXY"], text=True).strip()
    env.update({"GOPROXY": (artifact / "proxy").as_uri() + "," + fallback, "GONOSUMDB": "github.com/nexxus-io/keel/*", "GOSUMDB": "off", "GOWORK": "off", "GONOPROXY": "", "GOPRIVATE": "", "GIN_MODE": "release", "EXAMPLE_CONFIG_FILE": str(config), "EXAMPLE_JWT_KEY_FILE": str(key)})
    subprocess.run(["go", "mod", "edit", "-require=github.com/nexxus-io/keel/foundation@" + version, "-require=github.com/nexxus-io/keel/platform@" + version], cwd=example, env=env, check=True)
    subprocess.run(["go", "mod", "tidy"], cwd=example, env=env, check=True)
    binary = tmp / "server"
    subprocess.run(["go", "build", "-o", str(binary), "."], cwd=example, env=env, check=True)
    subprocess.run([binary, "migrate"], env=env, check=True)
    subprocess.run([binary, "bootstrap"], env=env, input=b"temporary-password-01", check=True)
    service = subprocess.Popen([binary, "serve"], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        for _ in range(100):
            if service.poll() is not None:
                raise RuntimeError("example exited before becoming ready")
            try:
                with urllib.request.urlopen("http://127.0.0.1:18082/health/ready", timeout=1) as response:
                    if response.status == 204:
                        break
            except (urllib.error.URLError, TimeoutError):
                time.sleep(0.1)
        else:
            raise RuntimeError("example did not become ready")

        def login(password):
            body = json.dumps({"login": "admin", "password": password}).encode()
            req = urllib.request.Request("http://127.0.0.1:18082/api/v1/auth/login", data=body, headers={"Content-Type": "application/json", "X-Keel-Request": "1"})
            with urllib.request.urlopen(req, timeout=3) as response:
                return json.load(response)["access_token"]

        token = login("temporary-password-01")
        request = urllib.request.Request("http://127.0.0.1:18082/api/v1/auth/me", headers={"Authorization": "Bearer " + token})
        with urllib.request.urlopen(request, timeout=3) as response:
            account = json.load(response)
        if account["login"] != "admin" or account["must_change_password"] is not True:
            raise RuntimeError("bootstrap account does not require password change")
        body = json.dumps({"current_password": "temporary-password-01", "new_password": "temporary-password-02"}).encode()
        request = urllib.request.Request("http://127.0.0.1:18082/api/v1/auth/password", method="PUT", data=body, headers={"Content-Type": "application/json", "X-Keel-Request": "1", "Authorization": "Bearer " + token})
        with urllib.request.urlopen(request, timeout=3) as response:
            if response.status != 204:
                raise RuntimeError("password change failed")
        token = login("temporary-password-02")
        for path in ("/api/v1/accounts?limit=20", "/api/v1/authorization/roles?limit=20", "/api/v1/organizations?limit=20", "/api/v1/navigation", "/api/v1/audit/events?limit=20"):
            request = urllib.request.Request("http://127.0.0.1:18082" + path, headers={"Authorization": "Bearer " + token})
            with urllib.request.urlopen(request, timeout=3) as response:
                if response.status != 200:
                    raise RuntimeError("system interface check failed")
        print("Independent consumer: migration, bootstrap, login and system interfaces passed")
    finally:
        service.terminate()
        service.wait(timeout=10)
