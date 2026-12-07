import { session, WriteOutcomeUnknown } from "@/auth/session";
import {
  parseAssignment,
  roleIDPattern,
  type AssignmentSet,
} from "./role-assignment-contract";

export class AssignmentConflict extends Error {}
function path(id: string): string {
  if (!roleIDPattern.test(id)) throw new Error("用户标识无效。");
  return `/api/v1/authorization/users/${id}/roles`;
}
export async function getAssignments(id: string): Promise<AssignmentSet> {
  const response = await session.authenticated(path(id));
  if (response.status === 403)
    throw new Error("没有管理该用户角色的权限，或用户受保护、已停用。");
  if (response.status === 409)
    throw new Error("当前角色授权状态异常，请联系管理员。");
  if (!response.ok)
    throw new Error("无法读取角色分配，请检查角色管理接口是否启用。");
  return parseAssignment(await response.json().catch(() => null));
}
export async function replaceAssignments(
  id: string,
  initial: AssignmentSet,
  selected: string[],
): Promise<void> {
  const response = await session.authorizedWrite(path(id), "PUT", {
    version: initial.version,
    role_ids: selected,
  });
  if (response.status === 403)
    throw new Error("无权授予所选角色，或该用户当前不可操作。");
  if (response.status === 400) throw new Error("角色标识或分配数据无效。");
  if (response.status === 409 || response.status === 404) {
    const body: unknown = await response.json().catch(() => null);
    const code =
      body && typeof body === "object" && "code" in body ? body.code : "";
    const message =
      code === "disabled_role"
        ? "不能新增已停用的角色。"
        : code === "inactive_role_permissions"
          ? "角色包含未注册权限，不能新增。"
          : code === "role_permission_state"
            ? "角色权限依赖状态异常。"
            : "分配或角色状态已变化。";
    throw new AssignmentConflict(`${message}请重新加载后核对。`);
  }
  if (!response.ok) throw new Error("角色分配失败，请检查登录状态。");
  try {
    const result = parseAssignment(
      await response.json().catch(() => null),
      true,
    );
    const wanted = [...selected].sort();
    const changed = wanted.join(",") !== initial.role_ids.join(",");
    if (
      response.status !== 200 ||
      result.role_ids.join(",") !== wanted.join(",") ||
      result.changed !== changed ||
      result.version !== initial.version + (changed ? 1 : 0)
    )
      throw new Error();
  } catch {
    throw new WriteOutcomeUnknown();
  }
}
