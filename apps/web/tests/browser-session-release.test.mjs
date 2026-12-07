import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { cpSync, mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync, appendFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

const source = resolve(dirname(fileURLToPath(import.meta.url)), "../packages/browser-session");

test("two projects can independently upgrade the packed browser session", (t) => {
  const root = mkdtempSync(join(tmpdir(), "keel-session-upgrade-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const artifacts = join(root, "artifacts");
  mkdirSync(artifacts);
  const pack = (version, updated) => {
    const dir = join(root, `package-${version}`);
    mkdirSync(dir);
    cpSync(join(source, "dist"), join(dir, "dist"), { recursive: true });
    cpSync(join(source, "README.md"), join(dir, "README.md"));
    const manifest = JSON.parse(readFileSync(join(source, "package.json"), "utf8"));
    manifest.version = version;
    writeFileSync(join(dir, "package.json"), JSON.stringify(manifest, null, 2));
    if (updated) {
      appendFileSync(join(dir, "dist/index.js"), '\nexport const __localUpgradeProbe = "v1.1";\n');
      appendFileSync(join(dir, "dist/index.d.ts"), '\nexport declare const __localUpgradeProbe: string;\n');
    }
    execFileSync("pnpm", ["pack", "--pack-destination", artifacts], { cwd: dir, stdio: "pipe" });
    return join(artifacts, `nexxus-io-keel-session-${version}.tgz`);
  };
  const v1 = pack("1.0.0", false);
  const v11 = pack("1.1.0", true);
  const business = 'globalThis.BroadcastChannel = undefined;\nconst session = await import("@nexxus-io/keel-session");\nconsole.log(JSON.stringify({ version: session.__localUpgradeProbe ?? "v1.0", sessionError: typeof session.SessionError }));\n';
  const setup = (name) => {
    const dir = join(root, name);
    mkdirSync(dir);
    writeFileSync(join(dir, "business.mjs"), business);
    return dir;
  };
  const install = (dir, artifact) => {
    writeFileSync(join(dir, "package.json"), JSON.stringify({ name: dir.endsWith("project-a") ? "project-a" : "project-b", private: true, type: "module", dependencies: { "@nexxus-io/keel-session": `file:${artifact}` } }, null, 2));
    execFileSync("pnpm", ["install", "--offline", "--ignore-scripts", "--no-frozen-lockfile"], { cwd: dir, stdio: "pipe" });
  };
  const check = (dir, version) => {
    const result = JSON.parse(execFileSync(process.execPath, ["business.mjs"], { cwd: dir, encoding: "utf8" }));
    assert.deepEqual(result, { version, sessionError: "function" });
    assert.equal(readFileSync(join(dir, "business.mjs"), "utf8"), business);
  };
  const a = setup("project-a");
  const b = setup("project-b");
  install(a, v1);
  install(b, v1);
  check(a, "v1.0");
  check(b, "v1.0");
  install(a, v11);
  check(a, "v1.1");
  check(b, "v1.0");
  install(b, v11);
  check(a, "v1.1");
  check(b, "v1.1");
});
