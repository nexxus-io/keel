export interface AuditEntry {
  id: string;
  actor_id: string;
  action: string;
  target_kind: string;
  target_id: string;
  occurred_at: string;
}

export interface AuditPage {
  entries: AuditEntry[];
  next_before: string;
}

const id = /^[1-9][0-9]{0,18}$/;
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

export function parseAuditPage(value: unknown): AuditPage {
  if (!value || typeof value !== "object") throw new Error("审计数据格式无效。");
  const page = value as Record<string, unknown>;
  if (!Array.isArray(page.entries) || page.entries.length > 100 ||
      typeof page.next_before !== "string" || (page.next_before !== "" && !id.test(page.next_before)))
    throw new Error("审计数据格式无效。");
  const entries: AuditEntry[] = [];
  const seen = new Set<string>();
  for (const value of page.entries) {
    if (!value || typeof value !== "object") throw new Error("审计数据格式无效。");
    const e = value as Record<string, unknown>;
    if (typeof e.id !== "string" || !id.test(e.id) || seen.has(e.id) ||
        typeof e.actor_id !== "string" || !uuid.test(e.actor_id) ||
        typeof e.action !== "string" || !e.action ||
        typeof e.target_kind !== "string" || !e.target_kind ||
        typeof e.target_id !== "string" || !e.target_id ||
        typeof e.occurred_at !== "string" || !Number.isFinite(Date.parse(e.occurred_at)))
      throw new Error("审计数据格式无效。");
    seen.add(e.id);
    entries.push(e as unknown as AuditEntry);
  }
  return { entries, next_before: page.next_before };
}
