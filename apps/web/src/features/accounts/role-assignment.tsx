import { useEffect, useRef, useState } from "react";
import { WriteOutcomeUnknown } from "@/auth/session";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { toast } from "@/components/ui/toast";
import {
  WorkbenchDrawer,
  WorkbenchDrawerBody,
  WorkbenchDrawerFooter,
  WorkbenchDrawerHeader,
} from "@/components/workbench-drawer";
import { listRoles } from "@/features/roles/api";
import type { RolePage } from "@/features/roles/contract";
import {
  getAssignments,
  replaceAssignments,
  AssignmentConflict,
} from "./role-assignment-api";
import { roleIDPattern, type AssignmentSet } from "./role-assignment-contract";
import type { AccountSummary } from "./contract";

export function RoleAssignment({
  account,
  close,
  refresh,
}: {
  account: AccountSummary;
  close: () => void;
  refresh: () => void;
}) {
  const [initial, setInitial] = useState<AssignmentSet | null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [rolePage, setRolePage] = useState<RolePage | null>(null);
  const [roleError, setRoleError] = useState("");
  const [roleLoading, setRoleLoading] = useState(true);
  const [roleNames, setRoleNames] = useState<Record<string, string>>({});
  const [searchInput, setSearchInput] = useState("");
  const [search, setSearch] = useState("");
  const [cursor, setCursor] = useState("");
  const [previous, setPrevious] = useState<string[]>([]);
  const [revision, setRevision] = useState(0);
  const [manualID, setManualID] = useState("");
  const [review, setReview] = useState(false);
  const [busy, setBusy] = useState(false);
  const [blocked, setBlocked] = useState("");
  const cancelButton = useRef<HTMLButtonElement>(null);
  const roleSearchField = useRef<HTMLInputElement>(null);
  const refocusRoles = useRef(false);

  useEffect(() => {
    let active = true;
    void getAssignments(account.id)
      .then((set) => {
        if (active) {
          setInitial(set);
          setSelected(set.role_ids);
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (active) {
          setError(err instanceof Error ? err.message : "读取角色分配失败。");
          setLoading(false);
        }
      });
    return () => {
      active = false;
    };
  }, [account.id]);
  useEffect(() => {
    let active = true;
    void listRoles(search, cursor)
      .then((page) => {
        if (active) {
          setRolePage(page);
          setRoleError("");
          setRoleLoading(false);
          setRoleNames((names) => ({
            ...names,
            ...Object.fromEntries(
              page.roles.map((role) => [role.id, role.name]),
            ),
          }));
        }
      })
      .catch((err: unknown) => {
        if (active) {
          setRolePage(null);
          setRoleError(err instanceof Error ? err.message : "角色列表不可用。");
          setRoleLoading(false);
        }
      });
    return () => {
      active = false;
    };
  }, [search, cursor, revision]);
  useEffect(() => {
    if (blocked && !busy) cancelButton.current?.focus();
  }, [blocked, busy]);
  useEffect(() => {
    if (!roleLoading && !review && refocusRoles.current) {
      refocusRoles.current = false;
      roleSearchField.current?.focus();
    }
  }, [roleLoading, review]);
  const added = selected.filter((id) => !initial?.role_ids.includes(id));
  const removed = (initial?.role_ids ?? []).filter(
    (id) => !selected.includes(id),
  );
  const changed = added.length > 0 || removed.length > 0;
  const label = (id: string) =>
    roleNames[id] ? `${roleNames[id]}（${id}）` : id;
  function addID() {
    const id = manualID.trim();
    if (!roleIDPattern.test(id)) {
      toast.add({ type: "error", title: "请输入有效的角色 ID。" });
      return;
    }
    if (selected.includes(id)) {
      toast.add({ type: "warning", title: "该角色已在选择中。" });
      return;
    }
    if (selected.length >= 1000) {
      toast.add({ type: "error", title: "最多分配 1000 个角色。" });
      return;
    }
    setSelected((current) => [...current, id]);
    setManualID("");
  }
  async function save() {
    if (!initial || busy || blocked || !changed) return;
    setBusy(true);
    try {
      await replaceAssignments(account.id, initial, selected);
      toast.add({ type: "success", title: "角色分配已更新" });
      close();
      refresh();
    } catch (err) {
      if (
        err instanceof AssignmentConflict ||
        err instanceof WriteOutcomeUnknown
      )
        setBlocked(err.message);
      toast.add({
        type: "error",
        title: err instanceof Error ? err.message : "角色分配失败。",
      });
    } finally {
      setBusy(false);
    }
  }
  return (
    <WorkbenchDrawer
      open
      onOpenChange={(open) => {
        if (!open && !busy) close();
      }}
    >
      <WorkbenchDrawerHeader
        title={review ? "确认角色变更" : "分配用户角色"}
        description={`目标账号：${account.login}。仅可分配当前账号有权授予的角色，保存时会重新校验。`}
      />
      <WorkbenchDrawerBody>
        {loading ? (
          <p role="status" className="text-sm text-muted-foreground">
            正在读取当前角色…
          </p>
        ) : error ? (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        ) : review ? (
          <div className="space-y-5 text-sm">
            <p>请确认对账号“{account.login}”的角色变更：</p>
            <div>
              <p className="font-medium">新增（{added.length}）</p>
              {added.length ? (
                <ul className="mt-2 space-y-1">
                  {added.map((id) => (
                    <li className="wrap-anywhere" key={id}>
                      {label(id)}
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="mt-2 text-muted-foreground">无</p>
              )}
            </div>
            <div>
              <p className="font-medium">移除（{removed.length}）</p>
              {removed.length ? (
                <ul className="mt-2 space-y-1">
                  {removed.map((id) => (
                    <li className="wrap-anywhere" key={id}>
                      {label(id)}
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="mt-2 text-muted-foreground">无</p>
              )}
            </div>
          </div>
        ) : (
          <div className="space-y-6 text-sm">
            <section>
              <h3 className="font-medium">已选择角色（{selected.length}）</h3>
              <p className="mt-1 text-xs text-muted-foreground">
                当前分配会完整保留，只有明确移除的角色才会撤销。
              </p>
              {selected.length ? (
                <ul className="mt-3 space-y-2">
                  {selected.map((id) => (
                    <li
                      key={id}
                      className="flex items-start justify-between gap-3 rounded-lg border p-3"
                    >
                      <span className="min-w-0 wrap-anywhere">{label(id)}</span>
                      <button
                        type="button"
                        className="workbench-link shrink-0 focus-visible:outline-2 focus-visible:outline-ring"
                        aria-label={`移除 ${label(id)}`}
                        onClick={() =>
                          setSelected((items) =>
                            items.filter((item) => item !== id),
                          )
                        }
                      >
                        移除
                      </button>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="mt-3 text-muted-foreground">未选择角色。</p>
              )}
            </section>
            <section className="space-y-3">
              <h3 className="font-medium">选择可查看的角色</h3>
              <div className="flex flex-wrap gap-2">
                <Label htmlFor="assign-role-search" className="sr-only">
                  搜索角色
                </Label>
                <Input
                  ref={roleSearchField}
                  id="assign-role-search"
                  value={searchInput}
                  onChange={(e) => setSearchInput(e.target.value)}
                  placeholder="搜索角色名称"
                  className="min-w-0 flex-1"
                />
                <Button
                  variant="outline"
                  disabled={roleLoading}
                  onClick={() => {
                    if (Array.from(searchInput).length > 180) {
                      toast.add({
                        type: "error",
                        title: "角色名称不能超过 180 个字符。",
                      });
                      return;
                    }
                    refocusRoles.current = true;
                    setRoleLoading(true);
                    setRolePage(null);
                    setCursor("");
                    setPrevious([]);
                    setSearch(searchInput);
                    setRevision((v) => v + 1);
                  }}
                >
                  搜索
                </Button>
              </div>
              {roleLoading ? (
                <p role="status" className="text-muted-foreground">
                  正在读取角色…
                </p>
              ) : roleError ? (
                <p className="text-muted-foreground">
                  {roleError} 可以使用下方角色 ID 添加。
                </p>
              ) : !rolePage?.roles.length ? (
                <p className="text-muted-foreground">没有符合条件的角色。</p>
              ) : (
                <div className="space-y-3 rounded-xl border p-4">
                  {rolePage.roles.map((role) => (
                    <div className="flex items-start gap-3" key={role.id}>
                      <Checkbox
                        id={`assign-${role.id}`}
                        aria-label={`选择 ${role.name}`}
                        checked={selected.includes(role.id)}
                        disabled={
                          !role.enabled && !initial?.role_ids.includes(role.id)
                        }
                        onCheckedChange={(checked) =>
                          setSelected((items) =>
                            checked
                              ? items.includes(role.id) || items.length >= 1000
                                ? items
                                : [...items, role.id]
                              : items.filter((id) => id !== role.id),
                          )
                        }
                      />
                      <div className="min-w-0">
                        <Label
                          htmlFor={`assign-${role.id}`}
                          className="wrap-anywhere leading-5"
                        >
                          {role.name}
                        </Label>
                        <p className="wrap-anywhere text-xs text-muted-foreground">
                          {role.id}
                          {role.enabled ? "" : " · 已停用，不能新增"}
                        </p>
                      </div>
                    </div>
                  ))}
                </div>
              )}
              <div className="flex items-center justify-between gap-2 text-muted-foreground">
                <span>第 {previous.length + 1} 页</span>
                <div className="flex gap-2">
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={roleLoading || previous.length === 0}
                    onClick={() => {
                      refocusRoles.current = true;
                      setRoleLoading(true);
                      setRolePage(null);
                      setCursor(previous[previous.length - 1]);
                      setPrevious((v) => v.slice(0, -1));
                    }}
                  >
                    上一页
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={roleLoading || !rolePage?.next_after}
                    onClick={() => {
                      if (!rolePage?.next_after) return;
                      refocusRoles.current = true;
                      setRoleLoading(true);
                      setPrevious((v) => [...v, cursor]);
                      setCursor(rolePage.next_after);
                      setRolePage(null);
                    }}
                  >
                    下一页
                  </Button>
                </div>
              </div>
            </section>
            <section className="space-y-2">
              <Label htmlFor="assign-role-id">按角色 ID 添加</Label>
              <div className="flex gap-2">
                <Input
                  id="assign-role-id"
                  value={manualID}
                  onChange={(e) => setManualID(e.target.value)}
                  placeholder="角色 UUID"
                />
                <Button variant="outline" onClick={addID}>
                  添加
                </Button>
              </div>
              <p className="text-xs text-muted-foreground">
                角色列表不可访问时也可输入 ID；服务端仍会核验角色和授予范围。
              </p>
            </section>
          </div>
        )}
        {blocked && (
          <p
            role="alert"
            className="mt-5 rounded-xl border bg-muted p-4 text-sm"
          >
            {blocked} 请关闭窗口并重新读取，核对实际分配后再操作。
          </p>
        )}
      </WorkbenchDrawerBody>
      <WorkbenchDrawerFooter>
        <Button
          ref={cancelButton}
          variant="outline"
          disabled={busy}
          onClick={close}
        >
          取消
        </Button>
        <div className="flex gap-2">
          {review && (
            <Button
              variant="outline"
              disabled={busy || !!blocked}
              onClick={() => setReview(false)}
            >
              返回修改
            </Button>
          )}
          <Button
            disabled={loading || !!error || busy || !!blocked || !changed}
            onClick={() => (review ? void save() : setReview(true))}
          >
            {busy ? "正在保存…" : review ? "确认保存" : "查看变更"}
          </Button>
        </div>
      </WorkbenchDrawerFooter>
    </WorkbenchDrawer>
  );
}
