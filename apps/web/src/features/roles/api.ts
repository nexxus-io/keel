import { session, WriteOutcomeUnknown } from "@/auth/session";
import { parseRolePage, type Role, type RolePage } from "./contract";

export class RoleConflict extends Error {}

export type RoleInput = {
  name: string;
  permissions: string[];
  scope: Role["scope"];
};

async function checkWrite(response: Response): Promise<void> {
  if (response.status === 403)
    throw new Error("没有操作该角色的权限，或所选权限和范围超出可授予范围。");
  if (response.status === 404)
    throw new RoleConflict("角色不存在，请刷新列表。");
  if (response.status === 400)
    throw new Error("角色信息无效，请检查权限、数据范围与组织 ID。");
  if (response.status === 409) {
    const body: unknown = await response.json().catch(() => null);
    const code =
      body && typeof body === "object" && "code" in body ? body.code : "";
    const messages: Record<string, string> = {
      role_assigned: "该角色仍分配给用户，请先移除分配并刷新列表。",
      protected_role: "内置角色受到保护，不能修改或删除。",
      version_conflict: "角色已被其他操作修改，请刷新列表。",
      inactive_permission_scope: "保留未注册权限时不能修改数据范围。",
      inactive_role_permissions: "角色含未注册权限，无法启用。",
      role_permission_state: "角色权限依赖状态异常，请刷新后核对。",
      role_name_taken: "角色名称已存在，请刷新后核对。",
    };
    throw new RoleConflict(
      typeof code === "string" && messages[code]
        ? messages[code]
        : "角色状态已变化，请刷新后核对。",
    );
  }
  if (!response.ok) throw new Error("操作失败，请检查当前登录状态。");
}

async function changedRole(
  response: Response,
  original: Role,
  expectedEnabled: boolean,
  expectedName: string,
): Promise<void> {
  const data: unknown = await response.json().catch(() => null);
  try {
    const role = parseRolePage({ roles: [data], next_after: "" }).roles[0];
    if (
      response.status !== 200 ||
      role.id !== original.id ||
      role.version !== original.version + 1 ||
      role.enabled !== expectedEnabled ||
      role.name !== expectedName
    )
      throw new Error();
  } catch {
    throw new WriteOutcomeUnknown();
  }
}

export async function listRoles(
  search: string,
  after: string,
): Promise<RolePage> {
  const query = new URLSearchParams({ limit: "20" });
  if (search) query.set("search", search);
  if (after) query.set("after", after);
  const response = await session.authenticated(
    `/api/v1/authorization/roles?${query}`,
  );
  if (!response.ok) {
    if (response.status === 403) throw new Error("没有查看角色的权限。");
    if (response.status === 422)
      throw new Error("结果范围过大，请输入更精确的角色名称。");
    if (response.status === 409)
      throw new Error("当前角色权限状态异常，请联系管理员。");
    throw new Error("无法加载角色列表，请稍后重试。");
  }
  return parseRolePage(await response.json().catch(() => null));
}

export async function createRole(input: RoleInput): Promise<void> {
  const response = await session.authorizedWrite(
    "/api/v1/authorization/roles",
    "POST",
    input,
  );
  if (response.status === 403)
    throw new Error(
      "没有创建该角色的权限，或所选权限和数据范围超出可授予范围。",
    );
  if (response.status === 400)
    throw new Error("角色信息无效，请检查权限、数据范围与组织 ID。");
  if (response.status === 409)
    throw new Error("角色名称已存在或当前角色权限状态异常，请刷新后核对。");
  if (!response.ok) throw new Error("创建角色失败，请检查当前登录状态。");
  const data: unknown = await response.json().catch(() => null);
  try {
    const page = parseRolePage({ roles: [data], next_after: "" });
    if (response.status !== 201 || page.roles[0].name !== input.name.trim())
      throw new Error();
  } catch {
    throw new WriteOutcomeUnknown();
  }
}

export async function reviseRole(role: Role, input: RoleInput): Promise<void> {
  const response = await session.authorizedWrite(
    `/api/v1/authorization/roles/${role.id}`,
    "PUT",
    { ...input, version: role.version },
  );
  await checkWrite(response);
  await changedRole(response, role, role.enabled, input.name.trim());
}

export async function setRoleStatus(role: Role): Promise<void> {
  const response = await session.authorizedWrite(
    `/api/v1/authorization/roles/${role.id}/status`,
    "PATCH",
    { version: role.version, enabled: !role.enabled },
  );
  await checkWrite(response);
  await changedRole(response, role, !role.enabled, role.name);
}

export async function deleteRole(role: Role): Promise<void> {
  const response = await session.authorizedWrite(
    `/api/v1/authorization/roles/${role.id}`,
    "DELETE",
    undefined,
    new URLSearchParams({ version: String(role.version) }),
  );
  await checkWrite(response);
  if (response.status !== 204) throw new WriteOutcomeUnknown();
}
