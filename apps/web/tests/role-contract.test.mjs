import assert from "node:assert/strict";
import { test } from "node:test";
import { parseRolePage } from "../src/features/roles/contract.ts";

test("role list validates returned scopes, permissions and pagination", () => {
  const id = "b36625a9-03d8-4224-8030-28b0f1a740ee";
  const role = {
    id,
    name: "运维",
    permissions: ["user.read"],
    scope: { kind: "all", organizations: [], include_descendants: false },
    enabled: true,
    built_in: false,
    version: 1,
  };
  assert.deepEqual(parseRolePage({ roles: [role], next_after: "" }).roles, [
    role,
  ]);
  assert.equal(parseRolePage({ roles: [], next_after: id }).next_after, id);
  const custom = {
    ...role,
    scope: { kind: "custom", organizations: [id], include_descendants: true },
  };
  assert.equal(
    parseRolePage({ roles: [custom], next_after: "" }).roles[0].scope.kind,
    "custom",
  );
  for (const bad of [
    { ...role, enabled: "true" },
    { ...role, permissions: ["user.read", "user.read"] },
    { ...role, permissions: ["invalid"] },
    {
      ...role,
      scope: { kind: "custom", organizations: [], include_descendants: false },
    },
    {
      ...role,
      scope: { kind: "all", organizations: [id], include_descendants: false },
    },
    { ...role, version: 0 },
  ])
    assert.throws(() => parseRolePage({ roles: [bad], next_after: "" }));
  assert.throws(() => parseRolePage({ roles: [], next_after: "invalid" }));
  const old = parseRolePage({ roles: [], next_after: "" });
  assert.equal(old.can_create, false);
  assert.deepEqual(old.permissions, []);
  const metadata = { roles: [], next_after: "", can_create: true, can_update: false, can_status: true, can_delete: false, permissions: [{ code: "user.read", requires: [] }, { code: "user.update", requires: ["user.read"] }] };
  assert.equal(parseRolePage(metadata).can_create, true);
  assert.throws(() => parseRolePage({ ...metadata, can_create: "true" }));
  assert.throws(() => parseRolePage({ ...metadata, permissions: [{ code: "user.update", requires: ["user.read"] }] }));
  assert.throws(() => parseRolePage({ ...metadata, permissions: [metadata.permissions[0], metadata.permissions[0]] }));
});
