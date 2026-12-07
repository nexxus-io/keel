import assert from "node:assert/strict";
import { test } from "node:test";
import { parseUnitPage } from "../src/features/organizations/contract.ts";

test("organization snapshots keep hidden parents distinct and old responses read-only", () => {
  const id = "b36625a9-03d8-4224-8030-28b0f1a740ee";
  const unit = {
    id,
    parent_id: "",
    parent_hidden: true,
    name: "部门",
    kind: "department",
    description: "",
    version: 1,
  };
  const result = parseUnitPage({ units: [unit], next_after: "" }).units[0];
  assert.equal(result.parent_hidden, true);
  assert.equal(result.can_create_child, false);
  assert.equal(result.can_update, false);
  assert.equal(result.can_move, false);
  assert.throws(() =>
    parseUnitPage({ units: [{ ...unit, parent_id: id }], next_after: "" }),
  );
  assert.throws(() =>
    parseUnitPage({ units: [{ ...unit, can_update: "true" }], next_after: "" }),
  );
  assert.throws(() =>
    parseUnitPage({ units: [{ ...unit, version: 0 }], next_after: "" }),
  );
  assert.throws(() => parseUnitPage({ units: [], next_after: "invalid" }));
  assert.throws(() => parseUnitPage({ units: [unit, unit], next_after: "" }));
});
