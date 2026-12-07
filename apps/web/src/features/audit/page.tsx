import { useEffect, useRef, useState, type FormEvent } from "react";
import { ChevronLeft, ChevronRight, RefreshCw, Search } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { toast } from "@/components/ui/toast";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow, TableToolbar } from "@/components/ui/table";
import { listAuditEvents } from "./api";
import type { AuditPage as Page } from "./contract";

export function AuditPage() {
  const [cursor, setCursor] = useState("");
  const [history, setHistory] = useState<string[]>([]);
  const [page, setPage] = useState<Page | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  const [actorInput, setActorInput] = useState("");
  const [actionInput, setActionInput] = useState("");
  const [sinceInput, setSinceInput] = useState("");
  const [untilInput, setUntilInput] = useState("");
  const [filters, setFilters] = useState({ actor: "", action: "", since: "", until: "" });
  const actorField = useRef<HTMLInputElement>(null);
  const restoreFocus = useRef(false);
  useEffect(() => {
    let active = true;
    void listAuditEvents(cursor, filters.actor, filters.action, filters.since, filters.until).then((result) => {
      if (active) { setPage(result); setError(""); setLoading(false); }
    }).catch((err: unknown) => {
      if (active) { setPage(null); setError(err instanceof Error ? err.message : "无法加载审计记录。"); setLoading(false); }
    });
    return () => { active = false; };
  }, [cursor, revision, filters]);
  useEffect(() => {
    if (!loading && restoreFocus.current) {
      restoreFocus.current = false;
      if (!document.activeElement || document.activeElement === document.body) actorField.current?.focus();
    }
  }, [loading]);
  function reload() {
    restoreFocus.current = true;
    setLoading(true); setPage(null); setError(""); setCursor(""); setHistory([]); setRevision((n) => n + 1);
  }
  function search(event: FormEvent) {
    event.preventDefault();
    const since = sinceInput ? new Date(sinceInput) : undefined;
    const until = untilInput ? new Date(untilInput) : undefined;
    if ((since && !Number.isFinite(since.getTime())) || (until && !Number.isFinite(until.getTime())) || (since && until && since >= until)) {
      toast.add({ type: "error", title: "请选择有效时间，结束时间须晚于开始时间。" });
      return;
    }
    setFilters({ actor: actorInput.trim(), action: actionInput.trim(), since: since?.toISOString() ?? "", until: until?.toISOString() ?? "" });
    reload();
  }
  return <section className="space-y-6" aria-labelledby="audit-title">
    <div><p className="text-sm font-medium text-primary">系统管理</p><h1 id="audit-title" className="mt-2 text-2xl font-semibold">操作审计</h1><p className="mt-2 text-sm text-muted-foreground">仅展示已接入的成功操作，查询本身也会记录审计。跨页结果不是固定快照。</p></div>
    <div className="min-w-0 overflow-hidden rounded-2xl border bg-card">
      <TableToolbar><form onSubmit={search} className="flex min-w-0 flex-1 flex-wrap items-end gap-2"><label className="sr-only" htmlFor="audit-actor">操作者 ID</label><Input ref={actorField} id="audit-actor" placeholder="操作者 ID" value={actorInput} onChange={(e) => setActorInput(e.target.value)} className="w-full max-w-xs" /><label className="sr-only" htmlFor="audit-action">操作代码</label><Input id="audit-action" placeholder="操作代码" value={actionInput} onChange={(e) => setActionInput(e.target.value)} className="w-full max-w-xs" /><label className="text-sm" htmlFor="audit-since">开始时间（含）<Input id="audit-since" type="datetime-local" value={sinceInput} onChange={(e) => setSinceInput(e.target.value)} /></label><label className="text-sm" htmlFor="audit-until">结束时间（不含）<Input id="audit-until" type="datetime-local" value={untilInput} onChange={(e) => setUntilInput(e.target.value)} /></label><Button type="submit" variant="outline" disabled={loading}><Search />查询</Button></form><Button variant="ghost" disabled={loading} onClick={reload}><RefreshCw />刷新</Button></TableToolbar>
      <Table><TableHeader><TableRow><TableHead>发生时间</TableHead><TableHead>操作者 ID</TableHead><TableHead>操作</TableHead><TableHead>目标类型</TableHead><TableHead>目标 ID</TableHead></TableRow></TableHeader>
        <TableBody>{loading ? <TableRow><TableCell colSpan={5} className="py-10 text-center text-muted-foreground">正在加载审计记录…</TableCell></TableRow> : error ? <TableRow><TableCell colSpan={5} className="py-10 text-center"><p role="alert" className="text-destructive">{error}</p><Button variant="outline" className="mt-4" onClick={reload}>重新加载</Button></TableCell></TableRow> : !page?.entries.length ? <TableRow><TableCell colSpan={5} className="py-10 text-center text-muted-foreground">没有审计记录。</TableCell></TableRow> : page.entries.map((entry) => <TableRow key={entry.id}><TableCell>{new Date(entry.occurred_at).toLocaleString()}</TableCell><TableCell>{entry.actor_id}</TableCell><TableCell>{entry.action}</TableCell><TableCell>{entry.target_kind}</TableCell><TableCell className="break-all">{entry.target_id}</TableCell></TableRow>)}</TableBody>
      </Table>
      <div className="flex items-center justify-end gap-2 px-4 py-3 sm:px-6"><Button variant="outline" disabled={loading || history.length === 0} onClick={() => { setLoading(true); setPage(null); setCursor(history[history.length - 1]); setHistory(history.slice(0, -1)); }}><ChevronLeft />上一页</Button><Button variant="outline" disabled={loading || !page?.next_before} onClick={() => { if (!page?.next_before) return; setLoading(true); setHistory([...history, cursor]); setCursor(page.next_before); setPage(null); }}>下一页<ChevronRight /></Button></div>
    </div>
  </section>;
}
