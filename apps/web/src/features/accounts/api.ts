import { session, WriteOutcomeUnknown } from "@/auth/session";
import { parseAccountPage, type AccountPage } from "./contract";
export type { AccountPage } from "./contract";

export class AccountConflict extends Error {
  constructor() {
    super("用户信息已变化，请刷新列表后重试。");
  }
}

function checkWrite(response: Response) {
  if (response.status === 403)
    throw new Error("没有操作该用户的权限，或该用户受到保护。");
  if (response.status === 409) throw new AccountConflict();
  if (response.status === 400) throw new Error("输入内容不符合要求。");
  if (!response.ok) throw new Error("操作失败，请检查当前登录状态。");
}

export async function updateProfile(
  id: string,
  profile: {
    display_name: string;
    email: string;
    phone: string;
    profile_version: number;
  },
): Promise<void> {
  const response = await session.authorizedWrite(
    `/api/v1/accounts/${id}/profile`,
    "PUT",
    profile,
  );
  checkWrite(response);
  const data: unknown = await response.json().catch(() => null);
  if (
    response.status !== 200 ||
    !data ||
    typeof data !== "object" ||
    !("id" in data) ||
    data.id !== id ||
    !("profile_version" in data) ||
    data.profile_version !== profile.profile_version + 1
  )
    throw new WriteOutcomeUnknown();
}

export async function changeStatus(
  id: string,
  version: number,
  enabled: boolean,
): Promise<void> {
  const response = await session.authorizedWrite(
    `/api/v1/accounts/${id}/status`,
    "PATCH",
    { version, enabled },
  );
  checkWrite(response);
  const data: unknown = await response.json().catch(() => null);
  if (
    response.status !== 200 ||
    !data ||
    typeof data !== "object" ||
    !("id" in data) ||
    data.id !== id ||
    !("enabled" in data) ||
    data.enabled !== enabled ||
    !("version" in data) ||
    !Number.isSafeInteger(data.version) ||
    !("changed" in data) ||
    typeof data.changed !== "boolean"
  )
    throw new WriteOutcomeUnknown();
}

// Session management routes are available only in distributed session mode.
export async function supportsSessionManagement(): Promise<boolean> {
  const response = await session.authenticated("/api/v1/auth/sessions");
  return response.ok;
}

export async function revokeSessions(id: string): Promise<void> {
  const response = await session.authorizedWrite(
    `/api/v1/accounts/${id}/sessions`,
    "DELETE",
    undefined,
  );
  checkWrite(response);
  if (response.status !== 204) throw new WriteOutcomeUnknown();
}

export async function resetPassword(
  id: string,
  version: number,
  temporaryPassword: string,
): Promise<void> {
  const response = await session.authorizedWrite(
    `/api/v1/accounts/${id}/password`,
    "PUT",
    { version, temporary_password: temporaryPassword },
  );
  checkWrite(response);
  if (response.status !== 204) throw new WriteOutcomeUnknown();
}

export async function listAccounts(
  search: string,
  after: string,
): Promise<AccountPage> {
  const query = new URLSearchParams({ limit: "20" });
  if (search) query.set("search", search);
  if (after) query.set("after", after);
  const response = await session.authenticated(`/api/v1/accounts?${query}`);
  if (!response.ok) {
    if (response.status === 403) throw new Error("没有查看用户的权限。");
    if (response.status === 422)
      throw new Error("结果范围过大，请输入更精确的账号名称。");
    throw new Error("无法加载用户列表，请稍后重试。");
  }
  return parseAccountPage(await response.json().catch(() => null));
}

export async function createAccount(
  login: string,
  password: string,
): Promise<void> {
  const response = await session.authorizedWrite("/api/v1/accounts", "POST", {
    login,
    initial_password: password,
  });
  if (response.status === 403)
    throw new Error("没有创建用户的权限或权限范围不足。");
  if (response.status === 409) throw new Error("该账号名称已存在。");
  if (response.status === 400) throw new Error("账号或初始密码不符合要求。");
  if (!response.ok) throw new Error("创建用户失败，请检查当前登录状态。");
  const data: unknown = await response.json().catch(() => null);
  if (
    response.status !== 201 ||
    !data ||
    typeof data !== "object" ||
    !("id" in data) ||
    typeof data.id !== "string" ||
    !("login" in data) ||
    typeof data.login !== "string"
  )
    throw new WriteOutcomeUnknown();
}
