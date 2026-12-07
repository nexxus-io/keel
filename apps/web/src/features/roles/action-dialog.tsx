import { useEffect, useRef, useState } from "react";
import { WriteOutcomeUnknown } from "@/auth/session";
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
import { deleteRole, RoleConflict, setRoleStatus } from "./api";
import type { Role } from "./contract";

export function RoleActionDialog({
  role,
  action,
  close,
  refresh,
}: {
  role: Role;
  action: "status" | "delete";
  close: () => void;
  refresh: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [blocked, setBlocked] = useState(false);
  const [blockedReason, setBlockedReason] = useState("");
  const cancelButton = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (blocked && !busy) cancelButton.current?.focus();
  }, [blocked, busy]);
  const label = action === "delete" ? "删除" : role.enabled ? "停用" : "启用";
  async function submit() {
    if (busy || blocked) return;
    setBusy(true);
    try {
      if (action === "delete") await deleteRole(role);
      else await setRoleStatus(role);
      toast.add({ type: "success", title: `角色已${label}` });
      close();
      refresh();
    } catch (error) {
      if (
        error instanceof RoleConflict ||
        error instanceof WriteOutcomeUnknown
      ) {
        setBlocked(true);
        setBlockedReason(error.message);
      }
      toast.add({
        type: "error",
        title: error instanceof Error ? error.message : "角色操作失败。",
      });
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) close();
      }}
    >
      <DialogContent showCloseButton={false}>
        <DialogHeader>
          <DialogTitle>{label}角色</DialogTitle>
          <DialogDescription>
            确定{label}角色“{role.name}”？
            {action === "delete"
              ? "已分配给用户的角色不能删除。"
              : role.enabled
                ? "停用后该角色的权限不再生效。"
                : "启用后角色权限将重新生效。"}
          </DialogDescription>
        </DialogHeader>
        {blocked && (
          <p role="alert" className="text-sm text-destructive">
            {blockedReason} 请关闭对话框并刷新列表，确认最新状态后再操作。
          </p>
        )}
        <DialogFooter>
          <Button
            ref={cancelButton}
            variant="outline"
            disabled={busy}
            onClick={close}
          >
            取消
          </Button>
          <Button
            variant={action === "delete" ? "destructive" : "default"}
            disabled={busy || blocked}
            onClick={() => void submit()}
          >
            {busy ? "正在处理…" : `确认${label}`}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
