import { useState } from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { toast } from "@/components/ui/toast";
import { WriteOutcomeUnknown } from "@/auth/session";
import { AccountConflict, changeStatus } from "./api";
import type { AccountSummary } from "./contract";

export function StatusDialog({
  account,
  close,
  refresh,
}: {
  account: AccountSummary;
  close: () => void;
  refresh: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [blocked, setBlocked] = useState(false);
  async function submit() {
    if (busy || blocked) return;
    setBusy(true);
    try {
      await changeStatus(account.id, account.version, !account.enabled);
      toast.add({
        type: "success",
        title: account.enabled ? "用户已停用" : "用户已启用",
      });
      close();
      refresh();
    } catch (error) {
      if (
        error instanceof AccountConflict ||
        error instanceof WriteOutcomeUnknown
      )
        setBlocked(true);
      toast.add({
        type: "error",
        title: error instanceof Error ? error.message : "状态修改失败。",
      });
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next && !busy) close();
      }}
    >
      <DialogContent showCloseButton={false}>
        <DialogHeader>
          <DialogTitle>{account.enabled ? "停用用户" : "启用用户"}</DialogTitle>
          <DialogDescription>
            确定{account.enabled ? "停用" : "启用"}账号“{account.login}”？
            {account.enabled
              ? "停用后该账号的现有会话将被撤销。"
              : "启用不会恢复之前的会话。"}
          </DialogDescription>
        </DialogHeader>
        {blocked && (
          <p role="alert" className="text-sm text-destructive">
            请先关闭对话框并刷新列表，确认状态后再操作。
          </p>
        )}
        <DialogFooter>
          <Button variant="outline" disabled={busy} onClick={close}>
            取消
          </Button>
          <Button disabled={busy || blocked} onClick={() => void submit()}>
            {busy ? "正在处理…" : "确认"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
