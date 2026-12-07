import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { toast } from "@/components/ui/toast";
import { listUnits } from "./api";
import type { UnitPage } from "./contract";

// Organization visibility is not permission to create a resource there.
// Callers must submit the selected ID for authorization by their own service.
export function OrganizationPicker({
  id,
  value,
  onChange,
  disabled,
}: {
  id: string;
  value: string;
  onChange: (value: string) => void;
  disabled: boolean;
}) {
  const [expanded, setExpanded] = useState(false);
  const [page, setPage] = useState<UnitPage | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [input, setInput] = useState("");
  const [search, setSearch] = useState("");
  const [cursor, setCursor] = useState("");
  const [previous, setPrevious] = useState<string[]>([]);
  const [revision, setRevision] = useState(0);
  const [selected, setSelected] = useState<{ id: string; name: string } | null>(
    null,
  );
  const searchRef = useRef<HTMLInputElement>(null);
  const refocus = useRef(false);

  useEffect(() => {
    if (!expanded) return;
    let active = true;
    void listUnits(search, cursor)
      .then((result) => {
        if (!active) return;
        setPage(result);
        setError("");
        setLoading(false);
      })
      .catch((err: unknown) => {
        if (!active) return;
        setPage(null);
        setError(err instanceof Error ? err.message : "无法读取组织列表。");
        setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [expanded, search, cursor, revision]);
  useEffect(() => {
    if (!loading && expanded && refocus.current) {
      refocus.current = false;
      searchRef.current?.focus();
    }
  }, [expanded, loading]);
  function searchPage() {
    if (loading || disabled) return;
    if (Array.from(input).length > 120 || /[\0\r\n]/.test(input)) {
      toast.add({ type: "error", title: "组织名称最多 120 个字符。" });
      return;
    }
    refocus.current = true;
    setLoading(true);
    setError("");
    setPage(null);
    setCursor("");
    setPrevious([]);
    setSearch(input);
    setRevision((current) => current + 1);
  }
  function turnPage(next: string, back: boolean) {
    refocus.current = true;
    setLoading(true);
    setPage(null);
    setCursor(next);
    setPrevious((items) => (back ? items.slice(0, -1) : [...items, cursor]));
  }
  return (
    <div className="space-y-3">
      <Label htmlFor={id} required>
        所属组织 ID
      </Label>
      <Input
        id={id}
        required
        disabled={disabled}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        placeholder="组织 UUID"
      />
      {selected && selected.id === value.trim() && (
        <p className="text-sm text-muted-foreground">已选择：{selected.name}</p>
      )}
      <Button
        type="button"
        variant="outline"
        disabled={disabled}
        aria-expanded={expanded}
        onClick={() => {
          if (!expanded) {
            setLoading(true);
            setError("");
          }
          setExpanded(!expanded);
        }}
      >
        {expanded ? "收起组织选择" : "选择组织"}
      </Button>
      <p className="text-xs text-muted-foreground">
        可选择有权查看的组织或手动输入 ID；能否在该组织创建资源由服务端校验。
      </p>
      {expanded && (
        <div className="space-y-3 rounded-xl border p-4 text-sm">
          <div className="flex flex-wrap gap-2">
            <Label htmlFor={`${id}-search`} className="sr-only">
              搜索组织名称
            </Label>
            <Input
              id={`${id}-search`}
              ref={searchRef}
              value={input}
              disabled={disabled}
              onChange={(event) => setInput(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") {
                  event.preventDefault();
                  searchPage();
                }
              }}
              placeholder="搜索组织名称"
              className="min-w-0 flex-1"
            />
            <Button
              type="button"
              variant="outline"
              disabled={loading || disabled}
              onClick={searchPage}
            >
              搜索组织
            </Button>
          </div>
          {loading ? (
            <p role="status" className="text-muted-foreground">
              正在读取组织…
            </p>
          ) : error ? (
            <p role="alert" className="text-destructive">
              {error} 可以手动输入组织 ID。
            </p>
          ) : !page?.units.length ? (
            <p className="text-muted-foreground">没有符合条件的组织。</p>
          ) : (
            <ul className="space-y-2">
              {page.units.map((unit) => (
                <li key={unit.id}>
                  <Button
                    type="button"
                    variant="outline"
                    disabled={disabled}
                    aria-label={`选择组织 ${unit.name}（${unit.id}）${value.trim() === unit.id ? "，已选择" : ""}`}
                    className="h-auto w-full justify-start whitespace-normal text-left"
                    onClick={() => {
                      setSelected({ id: unit.id, name: unit.name });
                      onChange(unit.id);
                    }}
                  >
                    <span className="min-w-0 wrap-anywhere">
                      {unit.name}（{unit.id}）
                      {value.trim() === unit.id ? " · 已选择" : ""}
                    </span>
                  </Button>
                </li>
              ))}
            </ul>
          )}
          <div className="flex items-center justify-between gap-2 text-muted-foreground">
            <span>第 {previous.length + 1} 页</span>
            <div className="flex gap-2">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={disabled || loading || !previous.length}
                onClick={() => turnPage(previous[previous.length - 1], true)}
              >
                上一页
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={disabled || loading || !page?.next_after}
                onClick={() => {
                  if (page?.next_after) turnPage(page.next_after, false);
                }}
              >
                下一页
              </Button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
