import hashlib
import importlib.util
import os
import pathlib
import shutil
import subprocess
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]


def command(args, cwd, env=None):
    result = subprocess.run(args, cwd=cwd, env=env, check=False, text=True, capture_output=True)
    if result.returncode:
        raise AssertionError(f"{args!r} failed with exit {result.returncode}:\n{result.stdout}\n{result.stderr}")
    return result.stdout


class LocalProxyTest(unittest.TestCase):
    def test_same_source_and_version_produce_same_checksums(self):
        with tempfile.TemporaryDirectory(prefix="keel-release-repro-") as name:
            base = pathlib.Path(name)
            for target in (base / "first", base / "second"):
                command(["python3", str(ROOT / "scripts/build-local-foundation.py"), str(target), "--version", "v0.1.0-dev.999"], ROOT)
            self.assertEqual((base / "first/SHA256SUMS").read_bytes(), (base / "second/SHA256SUMS").read_bytes())

    def test_snapshot_checksum_validation_detects_damage(self):
        with tempfile.TemporaryDirectory(prefix="keel-release-verify-") as name:
            artifact = pathlib.Path(name) / "artifact"
            command(["python3", str(ROOT / "scripts/build-local-foundation.py"), str(artifact), "--version", "v0.1.0-dev.1"], ROOT)
            spec = importlib.util.spec_from_file_location("verify_local_upgrade", ROOT / "scripts/verify-local-upgrade.py")
            verifier = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(verifier)
            self.assertEqual(verifier.inspect(artifact)[1], "v0.1.0-dev.1")
            archive = artifact / "proxy/github.com/nexxus-io/keel/foundation/@v/v0.1.0-dev.1.zip"
            with archive.open("ab") as output:
                output.write(b"damaged")
            with self.assertRaisesRegex(ValueError, "checksum mismatch"):
                verifier.inspect(artifact)

    def test_existing_destination_and_non_development_version_are_rejected(self):
        with tempfile.TemporaryDirectory(prefix="keel-release-protection-") as name:
            base = pathlib.Path(name)
            existing = base / "existing"
            existing.mkdir()
            sentinel = existing / "keep"
            sentinel.write_text("existing data")
            for destination, version in ((existing, "v0.1.0-dev.1"), (base / "release", "v1.0.0")):
                result = subprocess.run(["python3", str(ROOT / "scripts/build-local-foundation.py"), str(destination), "--version", version], cwd=ROOT, text=True, capture_output=True)
                self.assertNotEqual(result.returncode, 0)
            self.assertEqual(sentinel.read_text(), "existing data")
            self.assertFalse((base / "release").exists())

    def test_two_projects_observe_distinct_source_revisions(self):
        # Build two isolated source trees with an actual API behavior change.
        # The fixture is only an upgrade-mechanism test, not a permission migration.
        with tempfile.TemporaryDirectory(prefix="keel-distinct-revisions-") as name:
            base = pathlib.Path(name)
            builder = ROOT / "scripts/build-local-foundation.py"
            spec = importlib.util.spec_from_file_location("keel_snapshot_builder", builder)
            snapshot = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(snapshot)
            versions = ("v0.1.0-dev.101", "v0.1.0-dev.102")
            for version, marker in zip(versions, ("old", "new")):
                tree = base / marker
                tree.mkdir()
                for directory in ("foundation", "platform", "deploy"):
                    shutil.copytree(ROOT / directory, tree / directory)
                (tree / "platform/identity/upgrade_fixture.go").write_text(
                    'package identity\nfunc UpgradeFixture() string { return "' + marker + '" }\n', encoding="utf-8")
                snapshot.ROOT = tree
                snapshot.build(base / (marker + "-artifact"), version)
            fallback = command(["go", "env", "GOPROXY"], ROOT).strip()
            shared = pathlib.Path(command(["go", "env", "GOMODCACHE"], ROOT).strip()) / "cache/download"
            env = os.environ.copy()
            env.update({"GOWORK": "off", "GOTOOLCHAIN": "local", "GOPRIVATE": "", "GONOPROXY": "", "GOSUMDB": "off", "GOMODCACHE": str(base / "cache"), "GOPROXY": ",".join([(base / "new-artifact/proxy").as_uri(), (base / "old-artifact/proxy").as_uri(), shared.as_uri(), fallback])})
            source = 'package main\nimport ("fmt"; "github.com/nexxus-io/keel/platform/identity")\nfunc main(){fmt.Print(identity.UpgradeFixture())}\n'
            projects = [base / "alpha", base / "beta"]
            for project in projects:
                project.mkdir()
                (project / "go.mod").write_text("module example.com/" + project.name + "\n\ngo 1.26.4\n")
                (project / "main.go").write_text(source)
                command(["go", "get", "github.com/nexxus-io/keel/platform@" + versions[0]], project, env)
                command(["go", "mod", "tidy"], project, env)
                self.assertEqual(command(["go", "run", "."], project, env), "old")
            command(["go", "get", "github.com/nexxus-io/keel/platform@" + versions[1]], projects[0], env)
            for project, expected, version in zip(projects, ("new", "old"), reversed(versions)):
                command(["go", "mod", "tidy"], project, env)
                self.assertEqual(command(["go", "run", "."], project, env), expected)
                for module in ("foundation", "platform"):
                    selected = command(["go", "list", "-m", "-f", "{{.Version}}", "github.com/nexxus-io/keel/" + module], project, env).strip()
                    self.assertEqual(selected, version)
                self.assertEqual((project / "main.go").read_text(), source)

    def test_two_projects_pull_and_upgrade_independently(self):
        with tempfile.TemporaryDirectory(prefix="keel-release-test-") as name:
            base = pathlib.Path(name)
            for version in ("v0.1.0-dev.1", "v0.1.0-dev.2", "v0.1.0-dev.3"):
                command(["python3", str(ROOT / "scripts/build-local-foundation.py"), str(base / version), "--version", version], ROOT)
                self.assertTrue((base / version / "operations/README.md").is_file())
                for line in (base / version / "SHA256SUMS").read_text().splitlines():
                    digest, relative = line.split("  ", 1)
                    self.assertEqual(hashlib.sha256((base / version / relative).read_bytes()).hexdigest(), digest)
            fallback = command(["go", "env", "GOPROXY"], ROOT).strip()
            shared_cache = pathlib.Path(command(["go", "env", "GOMODCACHE"], ROOT).strip()) / "cache/download"
            env = os.environ.copy()
            env.update({"GOWORK": "off", "GOTOOLCHAIN": "local", "GOPRIVATE": "", "GONOPROXY": "", "GOSUMDB": "off", "GONOSUMDB": "github.com/nexxus-io/keel/*", "GOMODCACHE": str(base / "cache"), "GOPROXY": ",".join([(base / "v0.1.0-dev.3/proxy").as_uri(), (base / "v0.1.0-dev.2/proxy").as_uri(), (base / "v0.1.0-dev.1/proxy").as_uri(), shared_cache.as_uri(), fallback])})
            example = base / "example"
            shutil.copytree(ROOT / "examples/base-consumer", example)
            # The fixture versions are built from the current checkout and
            # deliberately isolated from the real immutable development artifact.
            # Regenerate the fixture's checksum file for this temporary snapshot.
            (example / "go.sum").unlink(missing_ok=True)
            command(["go", "mod", "tidy"], example, env)
            command(["go", "test", "./..."], example, env)
            command(["go", "vet", "./..."], example, env)
            system_example = base / "system-example"
            shutil.copytree(ROOT / "examples/system-consumer", system_example)
            (system_example / "go.sum").unlink(missing_ok=True)
            # A previous snapshot may no longer be available to this consumer.
            # Updating both requirements locally must not fetch that old version.
            missing_version = "v0.1.0-dev.999999999"
            modules = ("foundation", "platform")
            for module in modules:
                command(["go", "mod", "edit", "-require=github.com/nexxus-io/keel/" + module + "@" + missing_version], system_example, env)
            command(["go", "mod", "edit", *["-require=github.com/nexxus-io/keel/" + module + "@v0.1.0-dev.3" for module in modules]], system_example, env)
            command(["go", "mod", "tidy"], system_example, env)
            command(["go", "test", "./..."], system_example, env)
            command(["go", "vet", "./..."], system_example, env)
            source = 'package main\nimport ("fmt"; "github.com/nexxus-io/keel/foundation/module"; "github.com/nexxus-io/keel/platform/identity"; "github.com/nexxus-io/keel/platform/systemmigrate")\nfunc main(){ var m module.Module; fmt.Printf("%T %T %T\\n",m,identity.Principal{},systemmigrate.Apply) }\n'
            projects = [base / "alpha", base / "beta"]
            for project in projects:
                project.mkdir()
                (project / "go.mod").write_text("module example.com/" + project.name + "\n\ngo 1.26.4\n")
                (project / "main.go").write_text(source)
                command(["go", "get", "github.com/nexxus-io/keel/platform@v0.1.0-dev.1", "github.com/nexxus-io/keel/foundation@v0.1.0-dev.1"], project, env)
                command(["go", "mod", "tidy"], project, env)
                command(["go", "run", "."], project, env)
            command(["go", "get", "github.com/nexxus-io/keel/platform@v0.1.0-dev.2", "github.com/nexxus-io/keel/foundation@v0.1.0-dev.2"], projects[0], env)
            for project, expected in zip(projects, ("v0.1.0-dev.2", "v0.1.0-dev.1")):
                command(["go", "mod", "tidy"], project, env)
                command(["go", "run", "."], project, env)
                for module in ("foundation", "platform"):
                    selected = command(["go", "list", "-m", "-f", "{{.Version}}", "github.com/nexxus-io/keel/" + module], project, env).strip()
                    self.assertEqual(selected, expected)
                self.assertEqual((project / "main.go").read_text(), source)


if __name__ == "__main__":
    unittest.main()
