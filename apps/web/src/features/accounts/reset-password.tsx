import { useState, type FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { toast } from "@/components/ui/toast";
import {
  WorkbenchDrawer,
  WorkbenchDrawerBody,
  WorkbenchDrawerFooter,
  WorkbenchDrawerHeader,
} from "@/components/workbench-drawer";
import { WriteOutcomeUnknown } from "@/auth/session";
import { AccountConflict, resetPassword } from "./api";
import type { AccountSummary } from "./contract";

export function ResetPassword({
  account,
  close,
  refresh,
}: {
  account: AccountSummary;
  close: () => void;
  refresh: () => void;
}) {
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [blocked, setBlocked] = useState(false);
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy || blocked) return;
    const n = new TextEncoder().encode(password).length;
    if (n < 10 || n > 72) {
      toast.add({ type: "error", title: "临时密码需要为 10 至 72 字节。" });
      return;
    }
    if (password !== confirm) {
      toast.add({ type: "error", title: "两次输入的临时密码不一致。" });
      return;
    }
    setBusy(true);
    try {
      await resetPassword(account.id, account.version, password);
      setPassword("");
      setConfirm("");
      toast.add({
        type: "success",
        title: "密码已重置",
        description: "用户下次登录时需要修改密码。",
      });
      close();
      refresh();
    } catch (error) {
      if (
        error instanceof AccountConflict ||
        error instanceof WriteOutcomeUnknown
      ) {
        setBlocked(true);
        setPassword("");
        setConfirm("");
      }
      toast.add({
        type: "error",
        title: error instanceof Error ? error.message : "密码重置失败。",
      });
    } finally {
      setBusy(false);
    }
  }
  return (
    <WorkbenchDrawer
      open
      onOpenChange={(next) => {
        if (!next && !busy) close();
      }}
    >
      <form onSubmit={submit} className="flex min-h-0 flex-1 flex-col">
        <WorkbenchDrawerHeader
          title="重置密码"
          description={`账号：${account.login}。重置将撤销该账号的现有会话。`}
        />
        <WorkbenchDrawerBody>
          <div className="max-w-xl space-y-5">
            <div className="space-y-2">
              <Label htmlFor="reset-password" required>
                临时密码
              </Label>
              <Input
                id="reset-password"
                type="password"
                autoComplete="new-password"
                required
                value={password}
                disabled={busy || blocked}
                onChange={(e) => setPassword(e.target.value)}
              />
              <p className="text-xs text-muted-foreground">
                10 至 72 字节；请通过安全渠道交付给用户。
              </p>
            </div>
            <div className="space-y-2">
              <Label htmlFor="reset-confirm" required>
                确认临时密码
              </Label>
              <Input
                id="reset-confirm"
                type="password"
                autoComplete="new-password"
                required
                value={confirm}
                disabled={busy || blocked}
                onChange={(e) => setConfirm(e.target.value)}
              />
            </div>
            {blocked && (
              <p
                role="alert"
                className="rounded-xl border bg-muted p-4 text-sm"
              >
                请先确认操作结果并刷新列表，再决定是否重新操作。
              </p>
            )}
          </div>
        </WorkbenchDrawerBody>
        <WorkbenchDrawerFooter>
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={close}
          >
            取消
          </Button>
          <Button type="submit" disabled={busy || blocked}>
            {busy ? "正在重置…" : "确认重置"}
          </Button>
        </WorkbenchDrawerFooter>
      </form>
    </WorkbenchDrawer>
  );
}
