import { useEffect, useRef, useState, type FormEvent } from "react";
import {
  ChevronLeft,
  ChevronRight,
  Plus,
  RefreshCw,
  Search,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  TableToolbar,
} from "@/components/ui/table";
import { toast } from "@/components/ui/toast";
import { listRoles } from "./api";
import { scopeNames, type Role, type RolePage } from "./contract";
import { RoleDetail } from "./detail";
import { CreateRole } from "./create-role";
import { RoleActionDialog } from "./action-dialog";

export function RolesPage() {
  const [searchInput, setSearchInput] = useState("");
  const [search, setSearch] = useState("");
  const [cursor, setCursor] = useState("");
  const [previous, setPrevious] = useState<string[]>([]);
  const [page, setPage] = useState<RolePage | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  const [selected, setSelected] = useState<Role | null>(null);
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<Role | null>(null);
  const [acting, setActing] = useState<{
    role: Role;
    action: "status" | "delete";
  } | null>(null);
  const searchField = useRef<HTMLInputElement>(null);
  const refocus = useRef(false);

  useEffect(() => {
    let active = true;
    void listRoles(search, cursor)
      .then((result) => {
        if (active) {
          setPage(result);
          setError("");
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (active) {
          setPage(null);
          setError(err instanceof Error ? err.message : "无法加载角色列表。");
          setLoading(false);
        }
      });
    return () => {
      active = false;
    };
  }, [search, cursor, revision]);

  useEffect(() => {
    if (!loading && refocus.current) {
      refocus.current = false;
      searchField.current?.focus();
    }
  }, [loading]);

  function reload() {
    refocus.current = true;
    setLoading(true);
    setPage(null);
    setError("");
    setCursor("");
    setPrevious([]);
    setRevision((v) => v + 1);
  }
  function submitSearch(event: FormEvent) {
    event.preventDefault();
    if (Array.from(searchInput).length > 180) {
      toast.add({ type: "error", title: "角色名称不能超过 180 个字符。" });
      return;
    }
    setSearch(searchInput);
    reload();
  }

  return (
    <section className="space-y-6" aria-labelledby="roles-title">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <p className="text-sm font-medium text-primary">系统管理</p>
          <h1 id="roles-title" className="mt-2 text-2xl font-semibold">
            角色管理
          </h1>
          <p className="mt-2 text-sm text-muted-foreground">
            查看当前账号有权管理的角色及其权限。
          </p>
        </div>
        <div className="flex flex-col items-end gap-2">
          <Button
            disabled={loading || !page?.can_create || !page.permissions.length}
            onClick={() => setCreating(true)}
          >
            <Plus />
            新建角色
          </Button>
          {!loading &&
            page &&
            (!page.can_create || !page.permissions.length) && (
              <span className="text-xs text-muted-foreground">
                当前账号无创建权限或服务端尚未提供权限目录
              </span>
            )}
        </div>
      </div>
      <div className="min-w-0 overflow-hidden rounded-2xl border bg-card">
        <TableToolbar>
          <form
            onSubmit={submitSearch}
            className="flex min-w-0 flex-1 flex-wrap items-center gap-2"
          >
            <label htmlFor="role-search" className="sr-only">
              按角色名称搜索
            </label>
            <Input
              ref={searchField}
              id="role-search"
              placeholder="搜索角色名称"
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
              className="w-full max-w-xs"
            />
            <Button type="submit" variant="outline" disabled={loading}>
              <Search />
              搜索
            </Button>
          </form>
          <Button variant="ghost" disabled={loading} onClick={reload}>
            <RefreshCw />
            刷新
          </Button>
        </TableToolbar>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>角色名称</TableHead>
              <TableHead>数据范围</TableHead>
              <TableHead>权限数量</TableHead>
              <TableHead>状态</TableHead>
              <TableHead>类型</TableHead>
              <TableHead className="min-w-56">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              <TableRow>
                <TableCell
                  colSpan={6}
                  className="py-10 text-center text-muted-foreground"
                >
                  正在加载角色…
                </TableCell>
              </TableRow>
            ) : error ? (
              <TableRow>
                <TableCell colSpan={6} className="py-10 text-center">
                  <p role="alert" className="text-destructive">
                    {error}
                  </p>
                  <Button variant="outline" className="mt-4" onClick={reload}>
                    重新加载
                  </Button>
                </TableCell>
              </TableRow>
            ) : !page?.roles.length ? (
              <TableRow>
                <TableCell
                  colSpan={6}
                  className="py-10 text-center text-muted-foreground"
                >
                  没有符合条件的角色。
                </TableCell>
              </TableRow>
            ) : (
              page.roles.map((role) => (
                <TableRow key={role.id}>
                  <TableCell
                    className="max-w-64 truncate font-medium"
                    title={role.name}
                  >
                    {role.name}
                  </TableCell>
                  <TableCell>{scopeNames[role.scope.kind]}</TableCell>
                  <TableCell>{role.permissions.length}</TableCell>
                  <TableCell
                    className={
                      role.enabled ? "text-success" : "text-muted-foreground"
                    }
                  >
                    {role.enabled ? "启用" : "停用"}
                  </TableCell>
                  <TableCell>{role.built_in ? "内置" : "自定义"}</TableCell>
                  <TableCell>
                    <div className="flex items-center gap-3">
                      <button
                        type="button"
                        className="workbench-link focus-visible:outline-2 focus-visible:outline-ring"
                        aria-label={`查看 ${role.name} 详情`}
                        onClick={() => setSelected(role)}
                      >
                        详情
                      </button>
                      <span
                        title={
                          role.built_in
                            ? "内置角色受到保护"
                            : !page.can_update || !page.permissions.length
                              ? "无修改权限或服务端未提供权限目录"
                              : ""
                        }
                      >
                        <button
                          type="button"
                          className="workbench-link focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:text-muted-foreground/50"
                          disabled={
                            role.built_in ||
                            !page.can_update ||
                            !page.permissions.length
                          }
                          aria-label={`编辑 ${role.name}${role.built_in || !page.can_update || !page.permissions.length ? "，无权限或受保护" : ""}`}
                          onClick={() => setEditing(role)}
                        >
                          编辑
                        </button>
                      </span>
                      <span
                        title={
                          role.built_in
                            ? "内置角色受到保护"
                            : !page.can_status
                              ? "无角色状态管理权限"
                              : ""
                        }
                      >
                        <button
                          type="button"
                          className="workbench-link focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:text-muted-foreground/50"
                          disabled={role.built_in || !page.can_status}
                          aria-label={`${role.enabled ? "停用" : "启用"} ${role.name}${role.built_in || !page.can_status ? "，无权限或受保护" : ""}`}
                          onClick={() => setActing({ role, action: "status" })}
                        >
                          {role.enabled ? "停用" : "启用"}
                        </button>
                      </span>
                      <span
                        title={
                          role.built_in
                            ? "内置角色受到保护"
                            : !page.can_delete
                              ? "无角色删除权限"
                              : ""
                        }
                      >
                        <button
                          type="button"
                          className="workbench-link focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:text-muted-foreground/50"
                          disabled={role.built_in || !page.can_delete}
                          aria-label={`删除 ${role.name}${role.built_in || !page.can_delete ? "，无权限或受保护" : ""}`}
                          onClick={() => setActing({ role, action: "delete" })}
                        >
                          删除
                        </button>
                      </span>
                    </div>
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
        <div className="flex flex-wrap items-center justify-between gap-3 border-t px-4 py-4 text-sm text-muted-foreground sm:px-6">
          <span>
            第 {previous.length + 1} 页
            {page ? ` · 本页 ${page.roles.length} 条` : ""}
          </span>
          <div className="flex items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={loading || previous.length === 0}
              onClick={() => {
                setLoading(true);
                setPage(null);
                setCursor(previous[previous.length - 1]);
                setPrevious((v) => v.slice(0, -1));
              }}
            >
              <ChevronLeft />
              上一页
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={loading || !page?.next_after}
              onClick={() => {
                if (!page?.next_after) return;
                setLoading(true);
                setPrevious((v) => [...v, cursor]);
                setCursor(page.next_after);
                setPage(null);
              }}
            >
              下一页
              <ChevronRight />
            </Button>
          </div>
        </div>
      </div>
      {selected && (
        <RoleDetail role={selected} close={() => setSelected(null)} />
      )}
      {creating && page && (
        <CreateRole
          definitions={page.permissions}
          close={() => setCreating(false)}
          created={() => {
            setSearch("");
            setSearchInput("");
            reload();
          }}
        />
      )}
      {editing && page && (
        <CreateRole
          role={editing}
          definitions={page.permissions}
          close={() => setEditing(null)}
          created={reload}
        />
      )}
      {acting && (
        <RoleActionDialog
          role={acting.role}
          action={acting.action}
          close={() => setActing(null)}
          refresh={reload}
        />
      )}
    </section>
  );
}
