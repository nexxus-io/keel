import { createElement, useCallback, useEffect, useState } from "react";
import type { BusinessRoutes } from "./routes";
import { resolveBusinessPage } from "./routes";
import { ChevronRight, LogOut, Menu } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Brand } from "@/components/brand";
import { ThemeButton } from "@/components/theme-button";
import { notify } from "@/components/notify";
import { session, type Account } from "@/auth/session";
import { AccountsPage } from "@/features/accounts/page";

import { RolesPage } from "@/features/roles/page";
import { AuditPage } from "@/features/audit/page";
import { OrganizationsPage } from "@/features/organizations/page";
import { listManagement, MenuForbidden } from "@/features/navigation/api";
import { MenuManagement } from "@/features/navigation/page";
import type { ManageEntry } from "@/features/navigation/contract";

// Module routes cannot include query strings, so this local view cannot shadow
// a route contributed by a business module.
const menuSettingsPath = "/?view=menu-settings";

interface NavigationEntry {
  id: string;
  title: string;
  path: string;
  children: NavigationEntry[];
}
function validEntries(value: unknown, depth = 0): value is NavigationEntry[] {
  return (
    depth < 10 &&
    Array.isArray(value) &&
    value.length <= 1000 &&
    value.every(
      (item: unknown) =>
        !!item &&
        typeof item === "object" &&
        "id" in item &&
        typeof item.id === "string" &&
        "title" in item &&
        typeof item.title === "string" &&
        "path" in item &&
        typeof item.path === "string" &&
        (item.path === "" ||
          /^\/[a-zA-Z0-9_-]+(?:\/[a-zA-Z0-9_-]+)*$/.test(item.path)) &&
        "children" in item &&
        validEntries(item.children, depth + 1),
    )
  );
}
function Navigation({
  entries,
  active,
  select,
}: {
  entries: NavigationEntry[];
  active: string;
  select: (path: string) => void;
}) {
  return (
    <ul className="space-y-1">
      {entries.map((entry) => (
        <li key={entry.id}>
          {entry.children.length ? (
            <>
              <div className="px-3 pb-2 pt-5 text-xs font-medium text-muted-foreground">
                {entry.title}
              </div>
              <Navigation
                entries={entry.children}
                active={active}
                select={select}
              />
            </>
          ) : (
            <button
              type="button"
              onClick={() => select(entry.path)}
              aria-current={active === entry.path ? "page" : undefined}
              className={`flex w-full items-center justify-between rounded-xl px-3 py-2.5 text-left text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring ${active === entry.path ? "bg-accent text-accent-foreground font-medium" : "text-muted-foreground hover:bg-muted hover:text-foreground"}`}
            >
              <span>{entry.title}</span>
              <ChevronRight className="size-4" />
            </button>
          )}
        </li>
      ))}
    </ul>
  );
}
function findTitle(
  entries: NavigationEntry[],
  path: string,
): string | undefined {
  for (const entry of entries) {
    if (entry.path === path) return entry.title;
    const nested = findTitle(entry.children, path);
    if (nested) return nested;
  }
}
export function Workbench({ account, businessRoutes = {} }: { account: Account; businessRoutes?: BusinessRoutes }) {
  const [entries, setEntries] = useState<NavigationEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  const [mobileMenu, setMobileMenu] = useState(false);
  const [path, setPath] = useState(location.pathname + location.search);
  const [manageEntries, setManageEntries] = useState<ManageEntry[] | null>(
    null,
  );
  const [manageError, setManageError] = useState(false);
  const [manageRetry, setManageRetry] = useState(0);
  useEffect(() => {
    const listener = () => setPath(location.pathname + location.search);
    window.addEventListener("popstate", listener);
    return () => window.removeEventListener("popstate", listener);
  }, []);
  useEffect(() => {
    let active = true;
    void session
      .authenticated("/api/v1/navigation")
      .then(async (response) => {
        if (!response.ok)
          throw new Error("无法加载导航，请检查导航模块是否启用。");
        const data: unknown = await response.json();
        if (
          !data ||
          typeof data !== "object" ||
          !("entries" in data) ||
          !validEntries(data.entries)
        )
          throw new Error("导航数据格式无效。");
        if (active) {
          setEntries(data.entries);
          setError("");
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (active) {
          setError(err instanceof Error ? err.message : "无法加载导航。");
          setLoading(false);
        }
      });
    return () => {
      active = false;
    };
  }, [reload]);
  useEffect(() => {
    let active = true;
    void listManagement()
      .then((data) => {
        if (active) {
          setManageEntries(data);
          setManageError(false);
        }
      })
      .catch((error: unknown) => {
        if (active) {
          setManageEntries(null);
          setManageError(!(error instanceof MenuForbidden));
        }
      });
    return () => {
      active = false;
    };
  }, [manageRetry]);
  const select = useCallback((next: string) => {
    if (!next) return;
    history.pushState(null, "", next);
    setPath(next);
    setMobileMenu(false);
  }, []);
  const title =
    path === menuSettingsPath && manageEntries
      ? "菜单管理"
      : findTitle(entries, path);
  const BusinessPage = resolveBusinessPage(businessRoutes, path, title);
  return (
    <div className="min-h-screen bg-background lg:flex">
      <aside
        className={`${mobileMenu ? "block" : "hidden"} border-b bg-card p-5 lg:block lg:min-h-screen lg:w-64 lg:shrink-0 lg:border-b-0 lg:border-r`}
        aria-label="工作台导航"
      >
        <Brand compact />
        <div className="mt-8">
          <button
            type="button"
            onClick={() => select("/")}
            aria-current={path === "/" ? "page" : undefined}
            className={`w-full rounded-xl px-3 py-2.5 text-left text-sm focus-visible:outline-2 focus-visible:outline-ring ${path === "/" ? "bg-accent font-medium text-accent-foreground" : "text-muted-foreground hover:bg-muted"}`}
          >
            工作台首页
          </button>
          {loading ? (
            <p className="px-3 py-5 text-sm text-muted-foreground">
              正在加载导航…
            </p>
          ) : error ? (
            <div className="px-3 py-5 text-sm text-destructive">
              <p>{error}</p>
              <button
                type="button"
                className="workbench-link mt-2"
                onClick={() => {
                  setLoading(true);
                  setReload(reload + 1);
                }}
              >
                重新加载
              </button>
            </div>
          ) : (
            <Navigation entries={entries} active={path} select={select} />
          )}
        </div>
      </aside>
      <div className="min-w-0 flex-1">
        <header className="flex min-h-16 items-center justify-between gap-3 border-b bg-card px-5 sm:px-8">
          <div className="flex items-center gap-2">
            <Button
              variant="ghost"
              size="icon"
              className="lg:hidden"
              aria-label="切换导航"
              aria-expanded={mobileMenu}
              onClick={() => setMobileMenu(!mobileMenu)}
            >
              <Menu />
            </Button>
            <span className="text-sm text-muted-foreground">
              {title || "工作台"}
            </span>
          </div>
          <div className="flex items-center gap-2">
            {manageEntries && (
              <Button
                variant="ghost"
                size="sm"
                aria-current={path === menuSettingsPath ? "page" : undefined}
                onClick={() => select(menuSettingsPath)}
              >
                菜单管理
              </Button>
            )}
            {manageError && (
              <Button
                variant="ghost"
                size="sm"
                onClick={() => setManageRetry((n) => n + 1)}
              >
                重试菜单管理
              </Button>
            )}
            <span className="max-w-28 truncate text-sm text-muted-foreground sm:max-w-48">
              {account.login}
            </span>
            <ThemeButton />
            <Button
              variant="ghost"
              size="sm"
              onClick={() => void session.logout().catch(notify)}
            >
              <LogOut />
              退出
            </Button>
          </div>
        </header>
        <main className="mx-auto max-w-6xl p-5 sm:p-8">
          {path === "/system/users" && title ? (
            <AccountsPage />
          ) : path === "/system/roles" && title ? (
            <RolesPage />
          ) : path === "/system/organizations" && title ? (
            <OrganizationsPage />
          ) : path === "/system/audit" && title ? (
            <AuditPage />
          ) : BusinessPage ? (
            createElement(BusinessPage)
          ) : path === menuSettingsPath && manageEntries ? (
            <MenuManagement
              initial={manageEntries}
              navigationChanged={() => {
                setLoading(true);
                setReload((n) => n + 1);
              }}
            />
          ) : (
            <div className="rounded-3xl border bg-card p-7 sm:p-10">
              {path === "/" ? (
                <>
                  <p className="text-sm font-medium text-primary">工作台</p>
                  <h1 className="mt-3 text-3xl font-semibold">
                    欢迎，{account.login}
                  </h1>
                  <p className="mt-4 max-w-2xl text-sm leading-7 text-muted-foreground">
                    从导航进入已授权的管理模块。系统功能正在逐步接入，页面以实际可用状态为准。
                  </p>
                </>
              ) : (
                <>
                  <p className="text-sm font-medium text-primary">
                    工作台 / {title || "页面"}
                  </p>
                  <h1 className="mt-3 text-2xl font-semibold">
                    {title || "页面不可用"}
                  </h1>
                  <p className="mt-4 text-sm leading-7 text-muted-foreground">
                    {title
                      ? "此功能页面正在接入。"
                      : "该页面不存在或当前账号无权访问。"}
                  </p>
                  <Button
                    variant="outline"
                    className="mt-6"
                    onClick={() => select("/")}
                  >
                    返回首页
                  </Button>
                </>
              )}
            </div>
          )}
        </main>
      </div>
    </div>
  );
}
