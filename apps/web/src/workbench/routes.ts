import type { ComponentType } from "react";

export type BusinessRoutes = Readonly<Record<string, ComponentType>>;

const businessPath = /^\/[A-Za-z0-9_-]+(?:\/[A-Za-z0-9_-]+)*$/;

export function resolveBusinessPage(
  routes: BusinessRoutes,
  path: string,
  navigationTitle: string | undefined,
): ComponentType | undefined {
  if (!navigationTitle || !businessPath.test(path) ||
      path === "/system" || path.startsWith("/system/") ||
      !Object.prototype.hasOwnProperty.call(routes, path)) {
    return undefined;
  }
  return routes[path];
}
