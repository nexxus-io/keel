import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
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
import { WriteOutcomeUnknown } from "@/auth/session";
import { listManagement, MenuConflict, resetMenu } from "./api";
import type { ManageEntry } from "./contract";
import { MenuEditor } from "./editor";

type Row = { entry: ManageEntry; depth: number; parentHidden: boolean };
function flatten(
  entries: ManageEntry[],
  depth = 0,
  parentHidden = false,
): Row[] {
  return entries.flatMap((entry) => [
    { entry, depth, parentHidden },
    ...flatten(entry.children, depth + 1, parentHidden || entry.hidden),
  ]);
}
export function MenuManagement({
  initial,
  navigationChanged,
}: {
  initial: ManageEntry[];
  navigationChanged: () => void;
}) {
  const [entries, setEntries] = useState(initial);
  const [editing, setEditing] = useState<ManageEntry | null>(null);
  const [resetting, setResetting] = useState<ManageEntry | null>(null);
  const [busy, setBusy] = useState(false);
  const [blocked, setBlocked] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(1);
  const heading = useRef<HTMLHeadingElement>(null);
  const cancelReset = useRef<HTMLButtonElement>(null);
  const refocus = useRef(false);
  useEffect(() => {
    if (blocked && !busy) cancelReset.current?.focus();
  }, [blocked, busy]);
  useEffect(() => {
    let active = true;
    void listManagement()
      .then((value) => {
        if (active) {
          setEntries(value);
          setError("");
          setLoading(false);
          if (refocus.current) {
            refocus.current = false;
            heading.current?.focus();
          }
        }
      })
      .catch((err: unknown) => {
        if (active) {
          setEntries([]);
          setError(
            err instanceof Error && err.message
              ? err.message
              : "没有菜单管理权限。",
          );
          setLoading(false);
        }
      });
    return () => {
      active = false;
    };
  }, [revision]);
  function refresh() {
    refocus.current = true;
    setLoading(true);
    setError("");
    setRevision((n) => n + 1);
    navigationChanged();
  }
  async function reset() {
    if (!resetting || busy || blocked) return;
    setBusy(true);
    try {
      await resetMenu(resetting);
      toast.add({ type: "success", title: "已恢复模块默认配置" });
      setResetting(null);
      refresh();
    } catch (err) {
      if (err instanceof MenuConflict || err instanceof WriteOutcomeUnknown)
        setBlocked(true);
      toast.add({
        type: "error",
        title: err instanceof Error ? err.message : "恢复失败。",
      });
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="space-y-6" aria-labelledby="menu-title-heading">
      <div>
        <p className="text-sm font-medium text-primary">系统管理</p>
        <h1
          id="menu-title-heading"
          ref={heading}
          tabIndex={-1}
          className="mt-2 text-2xl font-semibold focus-visible:outline-2 focus-visible:outline-ring"
        >
          菜单管理
        </h1>
        <p className="mt-2 text-sm text-muted-foreground">
          维护已装配模块的菜单名称、图标标识、排序和显示状态。菜单隐藏不撤销业务权限。
        </p>
      </div>
      <div className="min-w-0 overflow-hidden rounded-2xl border bg-card">
        <TableToolbar>
          <span className="text-sm text-muted-foreground">
            按模块声明的层级显示，路径和权限由模块维护。
          </span>
          <Button variant="outline" disabled={loading} onClick={refresh}>
            刷新
          </Button>
        </TableToolbar>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>菜单</TableHead>
              <TableHead>来源模块</TableHead>
              <TableHead>路径／权限</TableHead>
              <TableHead>排序</TableHead>
              <TableHead>显示状态</TableHead>
              <TableHead>配置</TableHead>
              <TableHead className="min-w-40">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              <TableRow>
                <TableCell
                  colSpan={7}
                  className="py-10 text-center text-muted-foreground"
                >
                  正在读取菜单…
                </TableCell>
              </TableRow>
            ) : error ? (
              <TableRow>
                <TableCell
                  colSpan={7}
                  className="py-10 text-center text-destructive"
                  role="alert"
                >
                  {error}
                </TableCell>
              </TableRow>
            ) : !entries.length ? (
              <TableRow>
                <TableCell
                  colSpan={7}
                  className="py-10 text-center text-muted-foreground"
                >
                  当前没有菜单。
                </TableCell>
              </TableRow>
            ) : (
              flatten(entries).map(({ entry, depth, parentHidden }) => (
                <TableRow key={entry.id}>
                  {/* Hierarchy indentation is local to this tree table; headers keep normal alignment. */}
                  <TableCell>
                    <span
                      className="inline-block"
                      style={{ paddingLeft: `${depth * 16}px` }}
                    >
                      {depth > 0 ? "↳ " : ""}
                      {entry.title}
                    </span>
                    <p className="text-xs text-muted-foreground">{entry.id}</p>
                  </TableCell>
                  <TableCell>{entry.owner}</TableCell>
                  <TableCell>
                    <span className="wrap-anywhere">
                      {entry.path || "目录"}
                    </span>
                    <p className="wrap-anywhere text-xs text-muted-foreground">
                      {entry.permission || "—"}
                    </p>
                  </TableCell>
                  <TableCell>{entry.order}</TableCell>
                  <TableCell>
                    {entry.hidden
                      ? "已隐藏"
                      : parentHidden
                        ? "上级隐藏"
                        : "显示"}
                  </TableCell>
                  <TableCell>
                    {entry.using_default ? "模块默认" : "自定义"}
                  </TableCell>
                  <TableCell>
                    <div className="flex gap-3">
                      <button
                        type="button"
                        className="workbench-link focus-visible:outline-2 focus-visible:outline-ring"
                        aria-label={`编辑 ${entry.title}`}
                        onClick={() => setEditing(entry)}
                      >
                        编辑
                      </button>
                      <button
                        type="button"
                        className="workbench-link focus-visible:outline-2 focus-visible:outline-ring disabled:text-muted-foreground/50"
                        disabled={entry.using_default}
                        aria-label={`恢复 ${entry.title} 默认配置`}
                        onClick={() => {
                          setBlocked(false);
                          setResetting(entry);
                        }}
                      >
                        恢复默认
                      </button>
                    </div>
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </div>
      {editing && (
        <MenuEditor
          entry={editing}
          close={() => setEditing(null)}
          refresh={refresh}
        />
      )}
      {resetting && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open && !busy) setResetting(null);
          }}
        >
          <DialogContent showCloseButton={false}>
            <DialogHeader>
              <DialogTitle>恢复默认配置</DialogTitle>
              <DialogDescription>
                将“{resetting.title}
                ”的名称、图标、排序及显示状态恢复为模块默认值，后续跟随模块升级。确认继续？
              </DialogDescription>
            </DialogHeader>
            {blocked && (
              <p role="alert" className="text-sm text-destructive">
                请关闭窗口并刷新菜单，确认实际状态后再操作。
              </p>
            )}
            <DialogFooter>
              <Button
                ref={cancelReset}
                variant="outline"
                disabled={busy}
                onClick={() => setResetting(null)}
              >
                取消
              </Button>
              <Button disabled={busy || blocked} onClick={() => void reset()}>
                {busy ? "正在恢复…" : "确认恢复"}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
    </section>
  );
}
