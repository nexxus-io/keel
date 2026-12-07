const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

export interface MembershipSet {
  version: number;
  primary: string;
  organizations: string[];
  changed?: boolean;
}

export function parseMembership(
  value: unknown,
  requireChanged = false,
): MembershipSet {
  if (!value || typeof value !== "object")
    throw new Error("组织关系数据格式无效。");
  const data = value as Record<string, unknown>;
  if (
    !Number.isSafeInteger(data.version) ||
    (data.version as number) < 0 ||
    typeof data.primary !== "string" ||
    !Array.isArray(data.organizations) ||
    data.organizations.length > 1000 ||
    !data.organizations.every(
      (id: unknown) => typeof id === "string" && uuid.test(id),
    ) ||
    new Set(data.organizations).size !== data.organizations.length ||
    (data.organizations.length === 0
      ? data.primary !== ""
      : !data.organizations.includes(data.primary)) ||
    ("changed" in data && typeof data.changed !== "boolean") ||
    (requireChanged && typeof data.changed !== "boolean")
  ) {
    throw new Error("组织关系数据格式无效。");
  }
  return {
    version: data.version as number,
    primary: data.primary,
    organizations: [...data.organizations].sort(),
    ...(typeof data.changed === "boolean" ? { changed: data.changed } : {}),
  };
}
