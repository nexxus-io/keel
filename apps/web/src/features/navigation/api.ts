import { session, WriteOutcomeUnknown } from "@/auth/session";
import { parseEntry, parseManagement, type ManageEntry } from "./contract";

export class MenuForbidden extends Error {}
export class MenuConflict extends Error {}
export type MenuChange = Pick<
  ManageEntry,
  "title" | "icon" | "order" | "hidden"
>;
export async function listManagement(): Promise<ManageEntry[]> {
  const response = await session.authenticated("/api/v1/navigation/manage");
  if (response.status === 403 || response.status === 404)
    throw new MenuForbidden();
  if (!response.ok) throw new Error("无法读取菜单管理配置，请稍后重试。");
  return parseManagement(await response.json().catch(() => null));
}
async function handleWrite(
  response: Response,
  old: ManageEntry,
  input?: MenuChange,
) {
  if (response.status === 403) throw new Error("当前账号无权管理菜单。");
  if (response.status === 400) throw new Error("菜单配置无效，请检查输入。");
  if (response.status === 409 || response.status === 404)
    throw new MenuConflict("菜单配置或模块状态已变化。");
  if (!response.ok) throw new Error("菜单配置保存失败。");
  try {
    const result: unknown = await response.json().catch(() => null);
    if (
      !result ||
      typeof result !== "object" ||
      !("entry" in result) ||
      !("changed" in result) ||
      typeof result.changed !== "boolean"
    )
      throw new Error();
    const entry = parseEntry(result.entry);
    const changed = input
      ? old.title !== input.title ||
        old.icon !== input.icon ||
        old.order !== input.order ||
        old.hidden !== input.hidden
      : !old.using_default;
    if (
      response.status !== 200 ||
      entry.id !== old.id ||
      entry.owner !== old.owner ||
      entry.path !== old.path ||
      entry.permission !== old.permission ||
      result.changed !== changed ||
      entry.version !== old.version + (changed ? 1 : 0) ||
      (input &&
        (entry.title !== input.title ||
          entry.icon !== input.icon ||
          entry.order !== input.order ||
          entry.hidden !== input.hidden)) ||
      (!input && !entry.using_default)
    )
      throw new Error();
  } catch {
    throw new WriteOutcomeUnknown();
  }
}
export async function updateMenu(
  old: ManageEntry,
  input: MenuChange,
): Promise<void> {
  await handleWrite(
    await session.authorizedWrite(
      `/api/v1/navigation/manage/${old.id}`,
      "PUT",
      { ...input, version: old.version },
    ),
    old,
    input,
  );
}
export async function resetMenu(old: ManageEntry): Promise<void> {
  await handleWrite(
    await session.authorizedWrite(
      `/api/v1/navigation/manage/${old.id}/reset`,
      "POST",
      { version: old.version },
    ),
    old,
  );
}
