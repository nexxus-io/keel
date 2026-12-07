import { useEffect, useRef, useState, type FormEvent } from "react";
import { ChevronLeft, ChevronRight, RefreshCw, Search } from "lucide-react";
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
import { listUnits } from "./api";
import { kindNames, type Unit, type UnitPage } from "./contract";
import { UnitForm } from "./unit-form";
import { UnitDetail } from "./detail";

export function OrganizationsPage() {
  const [searchInput, setSearchInput] = useState("");
  const [search, setSearch] = useState("");
  const [cursor, setCursor] = useState("");
  const [previous, setPrevious] = useState<string[]>([]);
  const [page, setPage] = useState<UnitPage | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  const [form, setForm] = useState<{
    unit: Unit;
    mode: "create" | "edit";
  } | null>(null);
  const [detail, setDetail] = useState<Unit | null>(null);
  const searchField = useRef<HTMLInputElement>(null);
  const refocus = useRef(false);
  useEffect(() => {
    let active = true;
    void listUnits(search, cursor)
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
          setError(err instanceof Error ? err.message : "无法读取组织。");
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
    if (Array.from(searchInput).length > 120) {
      toast.add({ type: "error", title: "组织名称不能超过 120 个字符。" });
      return;
    }
    setSearch(searchInput);
    reload();
  }
  const names = new Map(page?.units.map((unit) => [unit.id, unit.name]) ?? []);
  const parentText = (unit: Unit) =>
    unit.parent_hidden
      ? "上级不可见"
      : !unit.parent_id
        ? "根组织"
        : names.has(unit.parent_id)
          ? `${names.get(unit.parent_id)}（${unit.parent_id}）`
          : `上级 ID：${unit.parent_id}`;
  return (
    <section className="space-y-6" aria-labelledby="organizations-title">
      <div>
        <p className="text-sm font-medium text-primary">系统管理</p>
        <h1 id="organizations-title" className="mt-2 text-2xl font-semibold">
          组织管理
        </h1>
        <p className="mt-2 text-sm text-muted-foreground">
          按权限查看和维护组织。上级可能因权限或分页不可见。
        </p>
      </div>
      <div className="min-w-0 overflow-hidden rounded-2xl border bg-card">
        <TableToolbar>
          <form
            onSubmit={submitSearch}
            className="flex min-w-0 flex-1 flex-wrap items-center gap-2"
          >
            <label htmlFor="organization-search" className="sr-only">
              搜索组织名称
            </label>
            <Input
              ref={searchField}
              id="organization-search"
              placeholder="搜索组织名称"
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
              <TableHead>组织名称</TableHead>
              <TableHead>类型</TableHead>
              <TableHead>上级组织</TableHead>
              <TableHead>说明</TableHead>
              <TableHead className="min-w-48">操作</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              <TableRow>
                <TableCell
                  colSpan={5}
                  className="py-10 text-center text-muted-foreground"
                >
                  正在加载组织…
                </TableCell>
              </TableRow>
            ) : error ? (
              <TableRow>
                <TableCell colSpan={5} className="py-10 text-center">
                  <p role="alert" className="text-destructive">
                    {error}
                  </p>
                  <Button variant="outline" className="mt-4" onClick={reload}>
                    重新加载
                  </Button>
                </TableCell>
              </TableRow>
            ) : !page?.units.length ? (
              <TableRow>
                <TableCell
                  colSpan={5}
                  className="py-10 text-center text-muted-foreground"
                >
                  没有符合条件的组织。
                </TableCell>
              </TableRow>
            ) : (
              page.units.map((unit) => (
                <TableRow key={unit.id}>
                  <TableCell
                    className="max-w-64 truncate font-medium"
                    title={`${unit.name}（${unit.id}）`}
                  >
                    {unit.name}
                  </TableCell>
                  <TableCell>{kindNames[unit.kind]}</TableCell>
                  <TableCell
                    className="max-w-80 truncate"
                    title={parentText(unit)}
                  >
                    {parentText(unit)}
                  </TableCell>
                  <TableCell
                    className="max-w-64 truncate"
                    title={unit.description}
                  >
                    {unit.description || "—"}
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center gap-3">
                      <button
                        type="button"
                        className="workbench-link focus-visible:outline-2 focus-visible:outline-ring"
                        aria-label={`查看 ${unit.name} 详情`}
                        onClick={() => setDetail(unit)}
                      >
                        详情
                      </button>
                      <span
                        title={
                          unit.can_create_child
                            ? ""
                            : "当前账号无权在该组织下创建"
                        }
                      >
                        <button
                          type="button"
                          className="workbench-link focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:text-muted-foreground/50"
                          disabled={!unit.can_create_child}
                          aria-label={`在 ${unit.name} 下新增组织${unit.can_create_child ? "" : "，无权限"}`}
                          onClick={() => setForm({ unit, mode: "create" })}
                        >
                          新增下级
                        </button>
                      </span>
                      <span
                        title={unit.can_update ? "" : "当前账号无权编辑该组织"}
                      >
                        <button
                          type="button"
                          className="workbench-link focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-not-allowed disabled:text-muted-foreground/50"
                          disabled={!unit.can_update}
                          aria-label={`编辑 ${unit.name}${unit.can_update ? "" : "，无权限"}`}
                          onClick={() => setForm({ unit, mode: "edit" })}
                        >
                          编辑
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
            {page ? ` · 本页 ${page.units.length} 条` : ""}
          </span>
          <div className="flex items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={loading || previous.length === 0}
              onClick={() => {
                refocus.current = true;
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
                refocus.current = true;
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
      {form && (
        <UnitForm
          unit={form.unit}
          mode={form.mode}
          close={() => setForm(null)}
          refresh={() => {
            if (form.mode === "create") {
              setSearch("");
              setSearchInput("");
            }
            reload();
          }}
        />
      )}
      {detail && <UnitDetail unit={detail} close={() => setDetail(null)} />}
    </section>
  );
}
