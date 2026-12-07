import { session, WriteOutcomeUnknown } from "@/auth/session";
import {
  parseCreatedUnit,
  parseUnitPage,
  type Kind,
  type Unit,
  type UnitPage,
} from "./contract";

export class OrganizationConflict extends Error {}
export interface UnitInput {
  name: string;
  kind: Kind;
  description: string;
}
export async function listUnits(
  search: string,
  after: string,
): Promise<UnitPage> {
  const query = new URLSearchParams({ limit: "20" });
  if (search) query.set("search", search);
  if (after) query.set("after", after);
  const response = await session.authenticated(
    `/api/v1/organizations?${query}`,
  );
  if (response.status === 403) throw new Error("没有查看组织的权限。");
  if (response.status === 422)
    throw new Error("结果范围过大，请输入更精确的组织名称。");
  if (!response.ok)
    throw new Error("无法加载组织列表，请检查组织管理模块是否启用。");
  return parseUnitPage(await response.json().catch(() => null));
}
async function checkWrite(response: Response): Promise<void> {
  if (response.status === 403)
    throw new Error("无权管理该组织或目标范围不允许。");
  if (response.status === 400) throw new Error("组织信息或上级组织无效。");
  if (response.status === 409 || response.status === 404) {
    const body: unknown = await response.json().catch(() => null);
    const code =
      body && typeof body === "object" && "code" in body ? body.code : "";
    const message =
      code === "organization_name_taken"
        ? "同级组织名称已存在。"
        : code === "invalid_organization_move"
          ? "不能移动根组织或将组织移动到自身及其下级。"
          : code === "inactive_permission_scope"
            ? "移动会影响未注册权限的范围，已被拒绝。"
            : "组织状态或版本已变化。";
    throw new OrganizationConflict(`${message}请刷新后核对。`);
  }
  if (!response.ok) throw new Error("组织操作失败，请检查登录状态。");
}
export async function createUnit(
  parent: Unit,
  input: UnitInput,
): Promise<void> {
  const response = await session.authorizedWrite(
    "/api/v1/organizations",
    "POST",
    { parent_id: parent.id, ...input },
  );
  await checkWrite(response);
  try {
    const unit = parseCreatedUnit(await response.json().catch(() => null));
    if (
      response.status !== 201 ||
      unit.parent_id !== parent.id ||
      unit.name !== input.name.trim() ||
      unit.version !== 1
    )
      throw new Error();
  } catch {
    throw new WriteOutcomeUnknown();
  }
}
export async function updateUnit(
  unit: Unit,
  input: UnitInput,
  parentID?: string,
): Promise<void> {
  const response = await session.authorizedWrite(
    `/api/v1/organizations/${unit.id}`,
    "PATCH",
    {
      ...input,
      version: unit.version,
      ...(parentID !== undefined ? { parent_id: parentID } : {}),
    },
  );
  await checkWrite(response);
  const data: unknown = await response.json().catch(() => null);
  if (
    response.status !== 200 ||
    !data ||
    typeof data !== "object" ||
    !("id" in data) ||
    data.id !== unit.id ||
    !("version" in data) ||
    data.version !== unit.version + 1
  )
    throw new WriteOutcomeUnknown();
}
