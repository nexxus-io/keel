import json
import pathlib
import shutil
import subprocess
import sys
import tempfile
import unittest


class ReleaseReadinessTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="keel-release-check-")
        self.addCleanup(self.temporary.cleanup)
        self.root = pathlib.Path(self.temporary.name)
        (self.root / "scripts").mkdir()
        shutil.copy(pathlib.Path(__file__).with_name("check-release-readiness.py"), self.root / "scripts")
        for directory, module in ((".", "example.com/project"), ("foundation", "example.com/foundation"), ("platform", "example.com/platform")):
            path = self.root / directory
            path.mkdir(exist_ok=True)
            (path / "go.mod").write_text(f"module {module}\n\ngo 1.25\n", encoding="utf-8")
        self.package = self.root / "apps/web/release/package.json"
        self.package.parent.mkdir(parents=True)
        self.package.write_text(json.dumps({"private": False, "license": "Apache-2.0"}), encoding="utf-8")
        session = self.root / "apps/web/packages/browser-session/package.json"
        session.parent.mkdir(parents=True)
        session.write_text(json.dumps({"private": True, "license": "Apache-2.0"}), encoding="utf-8")

    def check(self, *args):
        return subprocess.run([sys.executable, str(self.root / "scripts/check-release-readiness.py"), *args], capture_output=True, text=True, check=False)

    def test_reports_success_only_for_checked_conditions(self):
        result = self.check()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("still requires", result.stdout)

    def test_reports_local_and_package_blockers(self):
        (self.root / "platform/go.mod").write_text("module example.invalid/platform\n\ngo 1.25\n\nreplace example.com/foundation => ../foundation\n", encoding="utf-8")
        self.package.write_text(json.dumps({"private": True, "license": "UNLICENSED"}), encoding="utf-8")
        result = self.check()
        self.assertEqual(result.returncode, 1)
        for expected in ("module path is a placeholder", "local replacement", "package is private", "license is not specified"):
            self.assertIn(expected, result.stdout)

    def test_backend_check_accepts_only_root_development_replacements(self):
        module_root = "github.com/nexxus-io/keel"
        version = "v0.1.0-dev.7"
        for directory in ("foundation", "platform"):
            (self.root / directory / "go.mod").write_text(
                f"module {module_root}/{directory}\n\ngo 1.25\n"
                + (f"\nrequire {module_root}/foundation {version}\n" if directory == "platform" else ""),
                encoding="utf-8",
            )
        (self.root / "go.mod").write_text(
            f"module {module_root}\n\ngo 1.25\n\n"
            f"require {module_root}/foundation {version}\n"
            f"require {module_root}/platform {version}\n"
            f"replace {module_root}/foundation => ./foundation\n"
            f"replace {module_root}/platform => ./platform\n", encoding="utf-8",
        )
        self.package.write_text(json.dumps({"private": True, "license": "UNLICENSED"}), encoding="utf-8")
        result = self.check("--backend", "--version", version)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        result = self.check("--backend", "--version", "v0.1.0-dev.8")
        self.assertEqual(result.returncode, 1)
        self.assertIn("expected", result.stdout)
        with (self.root / "platform/go.mod").open("a", encoding="utf-8") as manifest:
            manifest.write(f"\nreplace {module_root}/foundation => ../foundation\n")
        result = self.check("--backend", "--version", version)
        self.assertEqual(result.returncode, 1)
        self.assertIn("platform: local replacement", result.stdout)

    def test_invalid_module_and_missing_package_fail_closed(self):
        (self.root / "foundation/go.mod").write_text("invalid", encoding="utf-8")
        self.package.unlink()
        result = self.check()
        self.assertEqual(result.returncode, 1)
        self.assertIn("cannot inspect go.mod", result.stdout)
        self.assertIn("cannot inspect package manifest", result.stdout)

    def test_placeholder_dependency_is_rejected_even_when_module_path_is_real(self):
        (self.root / "platform/go.mod").write_text("module example.com/platform\n\ngo 1.25\n\nrequire example.invalid/foundation v0.0.0\n", encoding="utf-8")
        result = self.check()
        self.assertEqual(result.returncode, 1)
        self.assertIn("dependency path is a placeholder: example.invalid/foundation", result.stdout)

    def test_unreleased_foundation_version_is_rejected(self):
        (self.root / "platform/go.mod").write_text("module example.com/platform\n\ngo 1.25\n\nrequire github.com/nexxus-io/keel/foundation v0.0.0\n", encoding="utf-8")
        result = self.check()
        self.assertEqual(result.returncode, 1)
        self.assertIn("unreleased placeholder version", result.stdout)



if __name__ == "__main__":
    unittest.main()
