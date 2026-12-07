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
import { createAccount } from "./api";

export function CreateAccount({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onCreated: () => void;
}) {
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [uncertain, setUncertain] = useState(false);
  function close() {
    if (!busy) {
      setLogin("");
      setPassword("");
      setConfirm("");
      setUncertain(false);
      onOpenChange(false);
    }
  }
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy || uncertain) return;
    const name = login.trim();
    const enc = new TextEncoder();
    if (
      !name ||
      enc.encode(name).length > 254 ||
      Array.from(name).some((char) => {
        const code = char.codePointAt(0) ?? 0;
        return code < 32 || (code >= 127 && code <= 159);
      })
    ) {
      toast.add({ type: "error", title: "请输入有效账号，最多 254 字节。" });
      return;
    }
    if (enc.encode(password).length < 10 || enc.encode(password).length > 72) {
      toast.add({ type: "error", title: "初始密码需要为 10 至 72 字节。" });
      return;
    }
    if (password !== confirm) {
      toast.add({ type: "error", title: "两次输入的初始密码不一致。" });
      return;
    }
    setBusy(true);
    try {
      await createAccount(name, password);
      setLogin("");
      setPassword("");
      setConfirm("");
      onOpenChange(false);
      toast.add({
        type: "success",
        title: "用户已创建",
        description: "账号尚未分配角色或组织。",
      });
      onCreated();
    } catch (error) {
      if (error instanceof WriteOutcomeUnknown) {
        setUncertain(true);
        setPassword("");
        setConfirm("");
      }
      toast.add({
        type: "error",
        title: error instanceof Error ? error.message : "创建用户失败。",
      });
    } finally {
      setBusy(false);
    }
  }
  return (
    <WorkbenchDrawer
      open={open}
      onOpenChange={(next) => {
        if (!next) close();
      }}
    >
      <form onSubmit={submit} className="flex min-h-0 flex-1 flex-col">
        <WorkbenchDrawerHeader
          title="新建用户"
          description="创建普通账号；角色和组织需后续单独分配。"
        />
        <WorkbenchDrawerBody>
          <div className="max-w-xl space-y-5">
            <div className="space-y-2">
              <Label htmlFor="new-login" required>
                账号
              </Label>
              <Input
                id="new-login"
                name="new-login"
                autoComplete="off"
                required
                value={login}
                onChange={(e) => setLogin(e.target.value)}
                disabled={busy || uncertain}
              />
              <p className="text-xs text-muted-foreground">
                最多 254 字节，首尾空格会自动去除。
              </p>
            </div>
            <div className="space-y-2">
              <Label htmlFor="new-user-password" required>
                初始密码
              </Label>
              <Input
                id="new-user-password"
                name="new-user-password"
                type="password"
                autoComplete="new-password"
                required
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                disabled={busy || uncertain}
              />
              <p className="text-xs text-muted-foreground">
                10 至 72 字节；用户首次登录后须修改密码。
              </p>
            </div>
            <div className="space-y-2">
              <Label htmlFor="new-user-confirm" required>
                确认初始密码
              </Label>
              <Input
                id="new-user-confirm"
                type="password"
                autoComplete="new-password"
                required
                value={confirm}
                onChange={(e) => setConfirm(e.target.value)}
                disabled={busy || uncertain}
              />
            </div>
            {uncertain && (
              <p
                role="alert"
                className="rounded-xl border bg-muted p-4 text-sm"
              >
                提交结果未知。请关闭抽屉并查询该账号，确认结果后再操作。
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
          <Button type="submit" disabled={busy || uncertain}>
            {busy ? "正在创建…" : "创建用户"}
          </Button>
        </WorkbenchDrawerFooter>
      </form>
    </WorkbenchDrawer>
  );
}
