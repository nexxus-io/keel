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
import { listUnits } from "@/features/organizations/api";
import { uuid, type UnitPage } from "@/features/organizations/contract";
import {
  getMembership,
  MembershipConflict,
  replaceMembership,
} from "./membership-api";
import type { MembershipSet } from "./membership-contract";
import type { AccountSummary } from "./contract";

export function Membership({
  account,
  close,
  refresh,
}: {
  account: AccountSummary;
  close: () => void;
  refresh: () => void;
}) {
  const [initial, setInitial] = useState<MembershipSet | null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [primary, setPrimary] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [page, setPage] = useState<UnitPage | null>(null);
  const [pageLoading, setPageLoading] = useState(true);
  const [pageError, setPageError] = useState("");
  const [names, setNames] = useState<Record<string, string>>({});
  const [input, setInput] = useState("");
  const [search, setSearch] = useState("");
  const [cursor, setCursor] = useState("");
  const [previous, setPrevious] = useState<string[]>([]);
  const [revision, setRevision] = useState(0);
  const [manual, setManual] = useState("");
  const [review, setReview] = useState(false);
  const [busy, setBusy] = useState(false);
  const [blocked, setBlocked] = useState("");
  const cancelButton = useRef<HTMLButtonElement>(null);
  const searchField = useRef<HTMLInputElement>(null);
  const refocus = useRef(false);

  useEffect(() => {
    let active = true;
    void getMembership(account.id)
      .then((value) => {
        if (active) {
          setInitial(value);
          setSelected(value.organizations);
          setPrimary(value.primary);
          setLoading(false);
        }
      })
      .catch((err: unknown) => {
        if (active) {
          setError(err instanceof Error ? err.message : "读取组织关系失败。");
          setLoading(false);
        }
      });
    return () => {
      active = false;
    };
  }, [account.id]);
  useEffect(() => {
    let active = true;
    void listUnits(search, cursor)
      .then((value) => {
        if (active) {
          setPage(value);
          setPageError("");
          setPageLoading(false);
          setNames((old) => ({
            ...old,
            ...Object.fromEntries(
              value.units.map((unit) => [unit.id, unit.name]),
            ),
          }));
        }
      })
      .catch((err: unknown) => {
        if (active) {
          setPage(null);
          setPageError(err instanceof Error ? err.message : "组织列表不可用。");
          setPageLoading(false);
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
    if (!pageLoading && !review && refocus.current) {
      refocus.current = false;
      searchField.current?.focus();
    }
  }, [pageLoading, review]);

  const added = selected.filter((id) => !initial?.organizations.includes(id));
  const removed = (initial?.organizations ?? []).filter(
    (id) => !selected.includes(id),
  );
  const changed =
    added.length > 0 || removed.length > 0 || primary !== initial?.primary;
  const label = (id: string) => (names[id] ? `${names[id]}（${id}）` : id);
  function add(id: string) {
    if (!uuid.test(id)) {
      toast.add({ type: "error", title: "请输入有效的组织 ID。" });
      return;
    }
    if (selected.includes(id)) {
      toast.add({ type: "warning", title: "该组织已在选择中。" });
      return;
    }
    if (selected.length >= 1000) {
      toast.add({ type: "error", title: "最多选择 1000 个组织。" });
      return;
    }
    setSelected((items) => [...items, id]);
    if (selected.length === 0) setPrimary(id);
  }
  function remove(id: string) {
    setSelected((items) => items.filter((item) => item !== id));
    if (primary === id) setPrimary("");
  }
  async function save() {
    if (
      !initial ||
      busy ||
      blocked ||
      !changed ||
      (selected.length > 0 && !primary)
    )
      return;
    setBusy(true);
    try {
      await replaceMembership(account.id, initial, primary, selected);
      toast.add({ type: "success", title: "组织关系已更新" });
      close();
      refresh();
    } catch (err) {
      if (
        err instanceof MembershipConflict ||
        err instanceof WriteOutcomeUnknown
      )
        setBlocked(err.message);
      toast.add({
        type: "error",
        title: err instanceof Error ? err.message : "组织关系保存失败。",
      });
    } finally {
      setBusy(false);
    }
  }
  function changePage(next: string, back: boolean) {
    refocus.current = true;
    setPageLoading(true);
    setPage(null);
    setCursor(next);
    setPrevious((old) => (back ? old.slice(0, -1) : [...old, cursor]));
  }
  return (
    <WorkbenchDrawer
      open
      onOpenChange={(open) => {
        if (!open && !busy) close();
      }}
    >
      <WorkbenchDrawerHeader
        title={review ? "确认组织变更" : "管理用户组织"}
        description={`目标账号：${account.login}。保存时服务端会重新检查用户、全部组织及角色权限。`}
      />
      <WorkbenchDrawerBody>
        {loading ? (
          <p role="status" className="text-sm text-muted-foreground">
            正在读取组织关系…
          </p>
        ) : error ? (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        ) : review ? (
          <div className="space-y-4 text-sm">
            <p>
              请确认对账号“{account.login}
              ”的组织变更。主组织变化可能影响用户的数据权限。
            </p>
            <div>
              <p className="font-medium">新增（{added.length}）</p>
              {added.length ? (
                <ul>
                  {added.map((id) => (
                    <li className="wrap-anywhere" key={id}>
                      {label(id)}
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="text-muted-foreground">无</p>
              )}
            </div>
            <div>
              <p className="font-medium">移除（{removed.length}）</p>
              {removed.length ? (
                <ul>
                  {removed.map((id) => (
                    <li className="wrap-anywhere" key={id}>
                      {label(id)}
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="text-muted-foreground">无</p>
              )}
            </div>
            <p className="wrap-anywhere">
              原主组织：{initial?.primary ? label(initial.primary) : "无"}
            </p>
            <p className="wrap-anywhere">
              新主组织：{primary ? label(primary) : "无"}
            </p>
          </div>
        ) : (
          <div className="space-y-6 text-sm">
            <section>
              <h3 className="font-medium">已选择组织（{selected.length}）</h3>
              <p className="mt-1 text-xs text-muted-foreground">
                已有组织会完整保留。选择了组织时必须指定一个主组织。
              </p>
              {selected.length ? (
                <ul className="mt-3 space-y-2">
                  {selected.map((id) => (
                    <li
                      key={id}
                      className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3"
                    >
                      <span className="min-w-0 wrap-anywhere">
                        {label(id)}
                        {primary === id ? " · 主组织" : ""}
                      </span>
                      <span className="flex shrink-0 gap-3">
                        {primary !== id && (
                          <button
                            type="button"
                            className="workbench-link focus-visible:outline-2 focus-visible:outline-ring"
                            aria-label={`设 ${label(id)} 为主组织`}
                            onClick={() => setPrimary(id)}
                          >
                            设为主组织
                          </button>
                        )}
                        <button
                          type="button"
                          className="workbench-link focus-visible:outline-2 focus-visible:outline-ring"
                          aria-label={`移除 ${label(id)}`}
                          onClick={() => remove(id)}
                        >
                          移除
                        </button>
                      </span>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="mt-3 text-muted-foreground">未选择组织。</p>
              )}
              {selected.length > 0 && !primary && (
                <p role="alert" className="mt-2 text-destructive">
                  请选择一个主组织。
                </p>
              )}
            </section>
            <section className="space-y-3">
              <h3 className="font-medium">选择可查看的组织</h3>
              <div className="flex flex-wrap gap-2">
                <Label htmlFor="member-search" className="sr-only">
                  搜索组织
                </Label>
                <Input
                  ref={searchField}
                  id="member-search"
                  value={input}
                  onChange={(e) => setInput(e.target.value)}
                  placeholder="搜索组织名称"
                  className="min-w-0 flex-1"
                />
                <Button
                  variant="outline"
                  disabled={pageLoading}
                  onClick={() => {
                    if (Array.from(input).length > 120) {
                      toast.add({
                        type: "error",
                        title: "组织名称不能超过 120 个字符。",
                      });
                      return;
                    }
                    refocus.current = true;
                    setPageLoading(true);
                    setPage(null);
                    setCursor("");
                    setPrevious([]);
                    setSearch(input);
                    setRevision((v) => v + 1);
                  }}
                >
                  搜索
                </Button>
              </div>
              {pageLoading ? (
                <p role="status" className="text-muted-foreground">
                  正在读取组织…
                </p>
              ) : pageError ? (
                <p className="text-muted-foreground">
                  {pageError} 可以使用下方组织 ID 添加。
                </p>
              ) : !page?.units.length ? (
                <p className="text-muted-foreground">没有符合条件的组织。</p>
              ) : (
                <div className="space-y-3 rounded-xl border p-4">
                  {page.units.map((unit) => (
                    <div className="flex items-start gap-3" key={unit.id}>
                      <Checkbox
                        id={`member-${unit.id}`}
                        aria-label={`选择 ${unit.name}`}
                        checked={selected.includes(unit.id)}
                        onCheckedChange={(checked) =>
                          checked ? add(unit.id) : remove(unit.id)
                        }
                      />
                      <div className="min-w-0">
                        <Label
                          htmlFor={`member-${unit.id}`}
                          className="wrap-anywhere leading-5"
                        >
                          {unit.name}
                        </Label>
                        <p className="wrap-anywhere text-xs text-muted-foreground">
                          {unit.id}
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
                    disabled={pageLoading || previous.length === 0}
                    onClick={() =>
                      changePage(previous[previous.length - 1], true)
                    }
                  >
                    上一页
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={pageLoading || !page?.next_after}
                    onClick={() => {
                      if (page?.next_after) changePage(page.next_after, false);
                    }}
                  >
                    下一页
                  </Button>
                </div>
              </div>
            </section>
            <section className="space-y-2">
              <Label htmlFor="member-id">按组织 ID 添加</Label>
              <div className="flex gap-2">
                <Input
                  id="member-id"
                  value={manual}
                  onChange={(e) => setManual(e.target.value)}
                  placeholder="组织 UUID"
                />
                <Button
                  variant="outline"
                  onClick={() => {
                    const id = manual.trim();
                    add(id);
                    if (uuid.test(id)) setManual("");
                  }}
                >
                  添加
                </Button>
              </div>
              <p className="text-xs text-muted-foreground">
                组织列表不可访问时也可输入 ID；服务端仍会校验组织和管理范围。
              </p>
            </section>
          </div>
        )}
        {blocked && (
          <p
            role="alert"
            className="mt-5 rounded-xl border bg-muted p-4 text-sm"
          >
            {blocked} 请关闭窗口并重新读取，核对实际组织关系后再操作。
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
            disabled={
              loading ||
              !!error ||
              busy ||
              !!blocked ||
              !changed ||
              (selected.length > 0 && !primary)
            }
            onClick={() => (review ? void save() : setReview(true))}
          >
            {busy ? "正在保存…" : review ? "确认保存" : "查看变更"}
          </Button>
        </div>
      </WorkbenchDrawerFooter>
    </WorkbenchDrawer>
  );
}
