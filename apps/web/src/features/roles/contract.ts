export interface Role {
  id: string;
  name: string;
  permissions: string[];
  scope: {
    kind: "self" | "organization" | "subtree" | "custom" | "all";
    organizations: string[];
    include_descendants: boolean;
  };
  enabled: boolean;
  built_in: boolean;
  version: number;
}

export interface RolePage {
  roles: Role[];
  next_after: string;
  can_create: boolean;
  can_update: boolean;
  can_status: boolean;
  can_delete: boolean;
  permissions: PermissionDefinition[];
}

export interface PermissionDefinition {
  code: string;
  requires: string[];
}

export const scopeNames: Record<Role["scope"]["kind"], string> = {
  self: "仅本人",
  organization: "所在组织",
  subtree: "所在组织及下级",
  custom: "指定组织",
  all: "全部数据",
};

const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const permission = /^[a-z][a-z0-9_-]*(\.[a-z][a-z0-9_-]*)+$/;

function isRole(value: unknown): value is Role {
  if (!value || typeof value !== "object") return false;
  const role = value as Record<string, unknown>;
  if (
    typeof role.id !== "string" ||
    !uuid.test(role.id) ||
    typeof role.name !== "string" ||
    !role.name.trim() ||
    Array.from(role.name).length > 180 ||
    typeof role.enabled !== "boolean" ||
    typeof role.built_in !== "boolean" ||
    !Number.isSafeInteger(role.version) ||
    (role.version as number) < 1 ||
    !Array.isArray(role.permissions) ||
    role.permissions.length < 1 ||
    role.permissions.length > 1000 ||
    !role.permissions.every(
      (p: unknown) =>
        typeof p === "string" && p.length <= 128 && permission.test(p),
    ) ||
    new Set(role.permissions).size !== role.permissions.length ||
    !role.scope ||
    typeof role.scope !== "object"
  )
    return false;
  const scope = role.scope as Record<string, unknown>;
  if (
    typeof scope.kind !== "string" ||
    !["self", "organization", "subtree", "custom", "all"].includes(
      scope.kind,
    ) ||
    typeof scope.include_descendants !== "boolean" ||
    !Array.isArray(scope.organizations) ||
    scope.organizations.length > 1000 ||
    !scope.organizations.every(
      (id: unknown) => typeof id === "string" && uuid.test(id),
    ) ||
    new Set(scope.organizations).size !== scope.organizations.length
  )
    return false;
  return scope.kind === "custom"
    ? scope.organizations.length > 0
    : scope.organizations.length === 0 && !scope.include_descendants;
}

export function parseRolePage(value: unknown): RolePage {
  if (!value || typeof value !== "object")
    throw new Error("角色列表数据格式无效。");
  const page = value as Record<string, unknown>;
  if (
    !Array.isArray(page.roles) ||
    page.roles.length > 20 ||
    !page.roles.every(isRole) ||
    typeof page.next_after !== "string" ||
    (page.next_after !== "" && !uuid.test(page.next_after)) ||
    ["can_create", "can_update", "can_status", "can_delete"].some(
      (key) => key in page && typeof page[key] !== "boolean",
    ) ||
    ("permissions" in page && !validDefinitions(page.permissions))
  )
    throw new Error("角色列表数据格式无效。");
  return {
    roles: page.roles,
    next_after: page.next_after,
    can_create: page.can_create === true,
    can_update: page.can_update === true,
    can_status: page.can_status === true,
    can_delete: page.can_delete === true,
    permissions: Array.isArray(page.permissions) ? page.permissions : [],
  };
}

function validDefinitions(value: unknown): value is PermissionDefinition[] {
  if (!Array.isArray(value) || value.length > 5000) return false;
  const codes = new Set<string>();
  for (const entry of value) {
    if (
      !entry ||
      typeof entry !== "object" ||
      typeof entry.code !== "string" ||
      entry.code.length > 128 ||
      !permission.test(entry.code) ||
      codes.has(entry.code) ||
      !Array.isArray(entry.requires) ||
      entry.requires.length > 1000 ||
      !entry.requires.every(
        (code: unknown) =>
          typeof code === "string" &&
          code.length <= 128 &&
          permission.test(code),
      ) ||
      new Set(entry.requires).size !== entry.requires.length
    )
      return false;
    codes.add(entry.code);
  }
  return value.every((entry) =>
    entry.requires.every((code: string) => codes.has(code)),
  );
}
