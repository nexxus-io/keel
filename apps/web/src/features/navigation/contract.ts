const identifier = /^[a-z][a-z0-9-]{0,63}$/;
const route = /^\/[a-zA-Z0-9_-]+(?:\/[a-zA-Z0-9_-]+)*$/;
export interface ManageEntry {
  id: string;
  owner: string;
  title: string;
  icon: string;
  path: string;
  permission: string;
  order: number;
  hidden: boolean;
  using_default: boolean;
  version: number;
  children: ManageEntry[];
}
export function parseManagement(value: unknown): ManageEntry[] {
  if (!value || typeof value !== "object" || !("entries" in value))
    throw new Error("菜单管理数据格式无效。");
  const ids = new Set<string>();
  function parse(items: unknown, depth: number): ManageEntry[] {
    if (!Array.isArray(items) || depth > 8 || ids.size + items.length > 1000)
      throw new Error("菜单管理数据格式无效。");
    return items.map((value: unknown) => {
      if (!value || typeof value !== "object")
        throw new Error("菜单管理数据格式无效。");
      const e = value as Record<string, unknown>;
      if (
        ids.size >= 1000 ||
        typeof e.id !== "string" ||
        !identifier.test(e.id) ||
        ids.has(e.id) ||
        typeof e.owner !== "string" ||
        !identifier.test(e.owner) ||
        typeof e.title !== "string" ||
        !e.title.trim() ||
        e.title.trim() !== e.title ||
        new TextEncoder().encode(e.title).length > 240 ||
        /[\0\r\n]/.test(e.title) ||
        typeof e.icon !== "string" ||
        (e.icon !== "" && !identifier.test(e.icon)) ||
        typeof e.path !== "string" ||
        (e.path !== "" && !route.test(e.path)) ||
        typeof e.permission !== "string" ||
        !Number.isSafeInteger(e.order) ||
        (e.order as number) < -100000 ||
        (e.order as number) > 100000 ||
        typeof e.hidden !== "boolean" ||
        typeof e.using_default !== "boolean" ||
        !Number.isSafeInteger(e.version) ||
        (e.version as number) < 0 ||
        !Array.isArray(e.children) ||
        (e.children.length > 0
          ? e.path !== "" || e.permission !== ""
          : e.path === "" || e.permission === "")
      )
        throw new Error("菜单管理数据格式无效。");
      ids.add(e.id);
      const children = e.children.length ? parse(e.children, depth + 1) : [];
      return {
        id: e.id,
        owner: e.owner,
        title: e.title,
        icon: e.icon,
        path: e.path,
        permission: e.permission,
        order: e.order as number,
        hidden: e.hidden,
        using_default: e.using_default,
        version: e.version as number,
        children,
      };
    });
  }
  return parse(value.entries, 1);
}
export function parseEntry(value: unknown): ManageEntry {
  return parseManagement({ entries: [value] })[0];
}
