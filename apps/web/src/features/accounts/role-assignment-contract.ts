export const roleIDPattern =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
export interface AssignmentSet {
  version: number;
  role_ids: string[];
  changed?: boolean;
}

export function parseAssignment(
  value: unknown,
  requireChanged = false,
): AssignmentSet {
  if (!value || typeof value !== "object")
    throw new Error("角色分配数据格式无效。");
  const data = value as Record<string, unknown>;
  if (
    !Number.isSafeInteger(data.version) ||
    (data.version as number) < 0 ||
    !Array.isArray(data.role_ids) ||
    data.role_ids.length > 1000 ||
    !data.role_ids.every(
      (id: unknown) => typeof id === "string" && roleIDPattern.test(id),
    ) ||
    new Set(data.role_ids).size !== data.role_ids.length ||
    ("changed" in data && typeof data.changed !== "boolean") ||
    (requireChanged && typeof data.changed !== "boolean")
  )
    throw new Error("角色分配数据格式无效。");
  return {
    version: data.version as number,
    role_ids: [...data.role_ids].sort(),
    ...(typeof data.changed === "boolean" ? { changed: data.changed } : {}),
  };
}
