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
import { listAccounts, supportsSessionManagement, type AccountPage } from "./api";
import { CreateAccount } from "./create-account";
import { EditProfile } from "./edit-profile";
import { ResetPassword } from "./reset-password";
import { StatusDialog } from "./status-dialog";
import { RoleAssignment } from "./role-assignment";
import { Membership } from "./membership";
import { RevokeSessions } from "./revoke-sessions";
import type { AccountSummary } from "./contract";

export function AccountsPage() {
  const [searchInput, setSearchInput] = useState("");
  const [search, setSearch] = useState("");
  const [cursor, setCursor] = useState("");
  const [previous, setPrevious] = useState<string[]>([]);
  const [page, setPage] = useState<AccountPage | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  const [drawer, setDrawer] = useState(false);
  const [editing, setEditing] = useState<AccountSummary | null>(null);
  const [resetting, setResetting] = useState<AccountSummary | null>(null);
  const [changing, setChanging] = useState<AccountSummary | null>(null);
  const [assigning, setAssigning] = useState<AccountSummary | null>(null);
  const [membership, setMembership] = useState<AccountSummary | null>(null);
  const [revoking, setRevoking] = useState<AccountSummary | null>(null);
  const [sessionsAvailable, setSessionsAvailable] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  const refocus = useRef(false);
  useEffect(() => {
    let active = true;
    void supportsSessionManagement().then((available) => {
      if (active) setSessionsAvailable(available);
    }).catch(() => {
      if (active) setSessionsAvailable(false);
    });
    return () => { active = false; };
  }, [revision]);
  useEffect(() => {
    let active = true;
    void listAccounts(search, cursor)
      .then((data) => {
        if (active) {
          setPage(data);
          setError("");
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (active) {
          setPage(null);
          setError(err instanceof Error ? err.message : "无法加载用户列表。");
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
      heading.current?.focus();
    }
  }, [loading]);
  function resetList() {
    refocus.current = true;
    setLoading(true);
    setPage(null);
    setError("");
    setCursor("");
    setPrevious([]);
    setRevision((v) => v + 1);
  }
  function refreshPage() {
    refocus.current = true;
    setLoading(true);
    setPage(null);
    setError("");
    setRevision((v) => v + 1);
  }
  function submitSearch(event: FormEvent) {
    event.preventDefault();
    if (new TextEncoder().encode(searchInput).length > 254) {
      toast.add({ type: "error", title: "查询条件不能超过 254 字节。" });
      return;
    }
    setLoading(true);
    setPage(null);
    setError("");
    setCursor("");
    setPrevious([]);
    setSearch(searchInput);
    setRevision((v) => v + 1);
  }
  return (
    <section className="space-y-6" aria-labelledby="accounts-title">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <p className="text-sm font-medium text-primary">系统管理</p>
          <h1
            id="accounts-title"
            ref={heading}
            tabIndex={-1}
            className="mt-2 text-2xl font-semibold focus-visible:outline-2 focus-visible:outline-ring"
          >
            用户管理
          </h1>
          <p className="mt-2 text-sm text-muted-foreground">
            查看当前账号有权访问的用户，管理入口由服务端授权。
          </p>
        </div>
        <div className="flex flex-col items-end gap-2">
          <Button
            disabled={loading || !page?.can_create}
            onClick={() => setDrawer(true)}
          >
            <Plus />
            新建用户
          </Button>
          {!loading && page && !page.can_create && (
            <span className="text-xs text-muted-foreground">
              当前账号没有全局创建权限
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
            <label htmlFor="account-search" className="sr-only">
              按账号搜索
            </label>
            <Input
              id="account-search"
              placeholder="搜索账号"
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
              className="w-full max-w-xs"
            />
            <Button type="submit" variant="outline" disabled={loading}>
              <Search />
              搜索
            </Button>
          </form>
          <Button variant="ghost" disabled={loading} onClick={resetList}>
            <RefreshCw />
            刷新
          </Button>
        </TableToolbar>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>账号</TableHead>
              <TableHead>姓名</TableHead>
              <TableHead>邮箱</TableHead>
              <TableHead>电话</TableHead>
              <TableHead>状态</TableHead>
              <TableHead>账号类型</TableHead>
              <TableHead className="min-w-96">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              <TableRow>
                <TableCell
                  colSpan={7}
                  className="py-10 text-center text-muted-foreground"
                >
                  正在加载用户…
                </TableCell>
              </TableRow>
            ) : error ? (
              <TableRow>
                <TableCell colSpan={7} className="py-10 text-center">
                  <p role="alert" className="text-destructive">
                    {error}
                  </p>
                  <Button
                    variant="outline"
                    className="mt-4"
                    onClick={() => {
                      setLoading(true);
                      setRevision((v) => v + 1);
                    }}
                  >
                    重新加载
                  </Button>
                </TableCell>
              </TableRow>
            ) : !page?.accounts.length ? (
              <TableRow>
                <TableCell
                  colSpan={7}
                  className="py-10 text-center text-muted-foreground"
                >
                  没有符合条件的用户。
                </TableCell>
              </TableRow>
            ) : (
              page.accounts.map((a) => (
                <TableRow key={a.id}>
                  <TableCell
                    className="max-w-64 truncate font-medium"
                    title={a.login}
                  >
                    {a.login}
                  </TableCell>
                  <TableCell>{a.display_name || "—"}</TableCell>
                  <TableCell className="max-w-64 truncate" title={a.email}>
                    {a.email || "—"}
                  </TableCell>
                  <TableCell>{a.phone || "—"}</TableCell>
                  <TableCell>
                    <span
                      className={
                        a.enabled ? "text-success" : "text-muted-foreground"
                      }
                    >
                      {a.enabled ? "启用" : "停用"}
                    </span>
                    {a.must_change_password && (
                      <span className="ml-2 text-xs text-muted-foreground">
                        待改密
                      </span>
                    )}
                  </TableCell>
                  <TableCell>
                    {a.super_admin ? "超级管理员" : "普通用户"}
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center gap-3">
                      <span
                        title={
                          a.can_update ? "" : "当前账号无权修改或该用户受保护"
                        }
                      >
                        <button
                          type="button"
                          className="workbench-link focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:text-muted-foreground/50"
                          disabled={!a.can_update}
                          aria-label={`编辑 ${a.login} 资料${a.can_update ? "" : "，无权限或受保护"}`}
                          onClick={() => setEditing(a)}
                        >
                          编辑
                        </button>
                      </span>
                      <span
                        title={
                          a.may_manage_membership
                            ? "打开后将检查全部组织及角色"
                            : "当前账号可能无权管理组织或该用户受保护、已停用"
                        }
                      >
                        <button
                          type="button"
                          className="workbench-link focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:text-muted-foreground/50"
                          disabled={!a.may_manage_membership}
                          aria-label={`管理 ${a.login} 组织${a.may_manage_membership ? "" : "，无权限、受保护或已停用"}`}
                          onClick={() => setMembership(a)}
                        >
                          组织
                        </button>
                      </span>
                      <span
                        title={
                          a.can_assign_roles
                            ? ""
                            : "当前账号无权分配角色或该用户受保护、已停用"
                        }
                      >
                        <button
                          type="button"
                          className="workbench-link focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:text-muted-foreground/50"
                          disabled={!a.can_assign_roles}
                          aria-label={`分配 ${a.login} 角色${a.can_assign_roles ? "" : "，无权限、受保护或已停用"}`}
                          onClick={() => setAssigning(a)}
                        >
                          角色
                        </button>
                      </span>
                      <span
                        title={
                          a.can_change_status
                            ? ""
                            : "当前账号无权修改状态或该用户受保护"
                        }
                      >
                        <button
                          type="button"
                          className="workbench-link focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:text-muted-foreground/50"
                          disabled={!a.can_change_status}
                          aria-label={`${a.enabled ? "停用" : "启用"} ${a.login}${a.can_change_status ? "" : "，无权限或受保护"}`}
                          onClick={() => setChanging(a)}
                        >
                          {a.enabled ? "停用" : "启用"}
                        </button>
                      </span>
                      <span
                        title={
                          a.can_reset_password
                            ? ""
                            : "当前账号无权重置密码或该用户受保护"
                        }
                      >
                        <button
                          type="button"
                          className="workbench-link focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:text-muted-foreground/50"
                          disabled={!a.can_reset_password}
                          aria-label={`重置 ${a.login} 密码${a.can_reset_password ? "" : "，无权限或受保护"}`}
                          onClick={() => setResetting(a)}
                        >
                          重置密码
                        </button>
                      </span>
                      {sessionsAvailable && (
                        <span title={a.can_change_status ? "" : "当前账号无权撤销会话或该用户受保护"}>
                          <button
                            type="button"
                            className="workbench-link focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:text-muted-foreground/50"
                            disabled={!a.can_change_status}
                            aria-label={`强制退出 ${a.login}${a.can_change_status ? "" : "，无权限或受保护"}`}
                            onClick={() => setRevoking(a)}
                          >强制退出</button>
                        </span>
                      )}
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
            {page ? ` · 本页 ${page.accounts.length} 条` : ""}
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
                setPrevious((p) => p.slice(0, -1));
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
                setPrevious((p) => [...p, cursor]);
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
      <CreateAccount
        open={drawer}
        onOpenChange={setDrawer}
        onCreated={resetList}
      />
      {editing && (
        <EditProfile
          account={editing}
          close={() => setEditing(null)}
          refresh={refreshPage}
        />
      )}
      {resetting && (
        <ResetPassword
          account={resetting}
          close={() => setResetting(null)}
          refresh={refreshPage}
        />
      )}
      {changing && (
        <StatusDialog
          account={changing}
          close={() => setChanging(null)}
          refresh={refreshPage}
        />
      )}
      {assigning && (
        <RoleAssignment
          account={assigning}
          close={() => setAssigning(null)}
          refresh={refreshPage}
        />
      )}
      {membership && (
        <Membership
          account={membership}
          close={() => setMembership(null)}
          refresh={refreshPage}
        />
      )}
      {revoking && (
        <RevokeSessions account={revoking} close={() => setRevoking(null)} refresh={refreshPage} />
      )}
    </section>
  );
}
