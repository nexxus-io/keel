import { useState } from "react";
import { WriteOutcomeUnknown } from "@/auth/session";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { toast } from "@/components/ui/toast";
import { revokeSessions } from "./api";
import type { AccountSummary } from "./contract";

export function RevokeSessions({ account, close, refresh }: { account: AccountSummary; close: () => void; refresh: () => void }) {
  const [busy, setBusy] = useState(false);
  const [blocked, setBlocked] = useState(false);
  async function submit() {
    if (busy || blocked) return;
    setBusy(true);
    try {
      await revokeSessions(account.id);
      toast.add({ type: "success", title: "该用户的会话已撤销" });
      close();
      refresh();
    } catch (error) {
      if (error instanceof WriteOutcomeUnknown) setBlocked(true);
      toast.add({ type: "error", title: error instanceof Error ? error.message : "撤销会话失败。" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog open onOpenChange={(open) => { if (!open && !busy) close(); }}>
      <DialogContent showCloseButton={false}>
        <DialogHeader>
          <DialogTitle>强制退出</DialogTitle>
          <DialogDescription>确定撤销账号“{account.login}”的所有会话？用户需要重新登录。</DialogDescription>
        </DialogHeader>
        {blocked && <p role="alert" className="text-sm text-destructive">操作结果未知，请先确认会话状态后再决定是否重新操作。</p>}
        <DialogFooter>
          <Button variant="outline" disabled={busy} onClick={close}>取消</Button>
          <Button disabled={busy || blocked} onClick={() => void submit()}>{busy ? "正在处理…" : "确认强制退出"}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
