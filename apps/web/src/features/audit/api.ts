import { session } from "@/auth/session";
import { parseAuditPage, type AuditPage } from "./contract";

export async function listAuditEvents(before: string, actor: string, action: string, since: string, until: string): Promise<AuditPage> {
  const query = new URLSearchParams({ limit: "20" });
  if (before) query.set("before", before);
  if (actor) query.set("actor_id", actor);
  if (action) query.set("action", action);
  if (since) query.set("since", since);
  if (until) query.set("until", until);
  const response = await session.authenticated(`/api/v1/audit/events?${query}`);
  if (response.status === 403) throw new Error("没有查看审计记录的全局权限。");
  if (response.status === 404) throw new Error("审计查询模块未启用。");
  if (response.status === 400) throw new Error("筛选条件无效，请检查操作者 ID、操作代码和时间范围。");
  if (!response.ok) throw new Error("无法加载审计记录，请稍后重试。");
  return parseAuditPage(await response.json().catch(() => null));
}
