import { session, WriteOutcomeUnknown } from "@/auth/session";
import { uuid } from "@/features/organizations/contract";
import { parseMembership, type MembershipSet } from "./membership-contract";

export class MembershipConflict extends Error {}
function path(id: string): string {
  if (!uuid.test(id)) throw new Error("用户标识无效。");
  return `/api/v1/organizations/members/${id}`;
}
export async function getMembership(id: string): Promise<MembershipSet> {
  const response = await session.authenticated(path(id));
  if (response.status === 403)
    throw new Error("无权管理该用户的全部组织或角色，或用户受保护、已停用。");
  if (!response.ok)
    throw new Error("无法读取组织关系，请检查组织管理模块是否启用。");
  return parseMembership(await response.json().catch(() => null));
}
export async function replaceMembership(
  id: string,
  initial: MembershipSet,
  primary: string,
  organizations: string[],
): Promise<void> {
  const response = await session.authorizedWrite(path(id), "PUT", {
    version: initial.version,
    primary,
    organizations,
  });
  if (response.status === 403)
    throw new Error("无权管理所选组织或目标用户当前不可操作。");
  if (response.status === 400) throw new Error("组织关系无效，请检查选择。");
  if (response.status === 409 || response.status === 404) {
    const body: unknown = await response.json().catch(() => null);
    const code =
      body && typeof body === "object" && "code" in body ? body.code : "";
    throw new MembershipConflict(
      code === "inactive_permission_scope"
        ? "更换主组织会影响未注册权限的范围。"
        : "组织关系或组织状态已变化。",
    );
  }
  if (!response.ok) throw new Error("组织关系保存失败，请检查登录状态。");
  try {
    const result = parseMembership(
      await response.json().catch(() => null),
      true,
    );
    const wanted = [...organizations].sort();
    const changed =
      initial.version === 0 ||
      primary !== initial.primary ||
      wanted.join(",") !== initial.organizations.join(",");
    if (
      response.status !== 200 ||
      result.primary !== primary ||
      result.organizations.join(",") !== wanted.join(",") ||
      result.changed !== changed ||
      result.version !== initial.version + (changed ? 1 : 0)
    )
      throw new Error();
  } catch {
    throw new WriteOutcomeUnknown();
  }
}
