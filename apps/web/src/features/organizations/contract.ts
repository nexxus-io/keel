export const uuid =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
export type Kind = "company" | "department" | "team";
export const kindNames: Record<Kind, string> = {
  company: "公司",
  department: "部门",
  team: "团队",
};
export interface Unit {
  id: string;
  parent_id: string;
  parent_hidden: boolean;
  name: string;
  kind: Kind;
  description: string;
  version: number;
  can_create_child: boolean;
  can_update: boolean;
  can_move: boolean;
}
export interface UnitPage {
  units: Unit[];
  next_after: string;
}
function parseUnit(value: unknown): Unit {
  if (!value || typeof value !== "object")
    throw new Error("组织数据格式无效。");
  const u = value as Record<string, unknown>;
  if (
    typeof u.id !== "string" ||
    !uuid.test(u.id) ||
    typeof u.parent_id !== "string" ||
    (u.parent_id !== "" && !uuid.test(u.parent_id)) ||
    typeof u.parent_hidden !== "boolean" ||
    (u.parent_hidden && u.parent_id !== "") ||
    typeof u.name !== "string" ||
    !u.name.trim() ||
    Array.from(u.name).length > 120 ||
    typeof u.kind !== "string" ||
    !["company", "department", "team"].includes(u.kind) ||
    typeof u.description !== "string" ||
    Array.from(u.description).length > 500 ||
    !Number.isSafeInteger(u.version) ||
    (u.version as number) < 1 ||
    ["can_create_child", "can_update", "can_move"].some(
      (key) => key in u && typeof u[key] !== "boolean",
    )
  )
    throw new Error("组织数据格式无效。");
  return {
    id: u.id,
    parent_id: u.parent_id,
    parent_hidden: u.parent_hidden,
    name: u.name,
    kind: u.kind as Kind,
    description: u.description,
    version: u.version as number,
    can_create_child: u.can_create_child === true,
    can_update: u.can_update === true,
    can_move: u.can_move === true,
  };
}
export function parseUnitPage(value: unknown): UnitPage {
  if (!value || typeof value !== "object")
    throw new Error("组织列表数据格式无效。");
  const page = value as Record<string, unknown>;
  if (
    !Array.isArray(page.units) ||
    page.units.length > 20 ||
    typeof page.next_after !== "string" ||
    (page.next_after !== "" && !uuid.test(page.next_after))
  )
    throw new Error("组织列表数据格式无效。");
  const units = page.units.map(parseUnit);
  if (new Set(units.map((unit) => unit.id)).size !== units.length)
    throw new Error("组织列表数据格式无效。");
  return { units, next_after: page.next_after };
}
export function parseCreatedUnit(value: unknown): Unit {
  return parseUnit(value);
}
