export interface AccountSummary {
  id: string;
  login: string;
  display_name: string;
  email: string;
  phone: string;
  enabled: boolean;
  super_admin: boolean;
  must_change_password: boolean;
  version: number;
  profile_version: number;
  can_update: boolean;
  can_change_status: boolean;
  can_reset_password: boolean;
  can_assign_roles: boolean;
  may_manage_membership: boolean;
}
export interface AccountPage {
  accounts: AccountSummary[];
  next_after: string;
  can_create: boolean;
}
function isAccount(value: unknown): value is AccountSummary {
  if (!value || typeof value !== "object") return false;
  const a = value as Record<string, unknown>;
  return (
    typeof a.id === "string" &&
    typeof a.login === "string" &&
    typeof a.display_name === "string" &&
    typeof a.email === "string" &&
    typeof a.phone === "string" &&
    typeof a.enabled === "boolean" &&
    typeof a.super_admin === "boolean" &&
    typeof a.must_change_password === "boolean" &&
    Number.isSafeInteger(a.version) &&
    Number.isSafeInteger(a.profile_version) &&
    [
      "can_update",
      "can_change_status",
      "can_reset_password",
      "can_assign_roles",
      "may_manage_membership",
    ].every((key) => !(key in a) || typeof a[key] === "boolean")
  );
}
export function parseAccountPage(data: unknown): AccountPage {
  if (
    !data ||
    typeof data !== "object" ||
    !("accounts" in data) ||
    !Array.isArray(data.accounts) ||
    !data.accounts.every(isAccount) ||
    !("next_after" in data) ||
    typeof data.next_after !== "string" ||
    ("can_create" in data && typeof data.can_create !== "boolean")
  )
    throw new Error("用户列表数据格式无效。");
  // An old backend has no capability field; default to read-only.
  return {
    accounts: data.accounts.map((account: AccountSummary) => ({
      ...account,
      can_update: account.can_update === true,
      can_change_status: account.can_change_status === true,
      can_reset_password: account.can_reset_password === true,
      can_assign_roles: account.can_assign_roles === true,
      may_manage_membership: account.may_manage_membership === true,
    })),
    next_after: data.next_after,
    can_create: "can_create" in data && data.can_create === true,
  };
}
