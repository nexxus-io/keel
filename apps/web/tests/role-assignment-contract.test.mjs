import assert from "node:assert/strict";
import { test } from "node:test";
import { parseAssignment } from "../src/features/accounts/role-assignment-contract.ts";

test("assignment snapshots reject malformed, duplicate or unsafe versions", () => {
  const id = "b36625a9-03d8-4224-8030-28b0f1a740ee";
  assert.deepEqual(parseAssignment({ version: 0, role_ids: [] }), {
    version: 0,
    role_ids: [],
  });
  assert.deepEqual(
    parseAssignment({ version: 1, role_ids: [id], changed: true }, true),
    { version: 1, role_ids: [id], changed: true },
  );
  for (const bad of [
    { version: -1, role_ids: [] },
    { version: Number.MAX_SAFE_INTEGER + 1, role_ids: [] },
    { version: 1, role_ids: [id, id] },
    { version: 1, role_ids: ["x"] },
    { version: 1, role_ids: [], changed: "false" },
  ])
    assert.throws(() => parseAssignment(bad));
  assert.throws(() => parseAssignment({ version: 1, role_ids: [] }, true));
});
