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
import { AccountConflict, updateProfile } from "./api";
import type { AccountSummary } from "./contract";

export function EditProfile({
  account,
  close,
  refresh,
}: {
  account: AccountSummary;
  close: () => void;
  refresh: () => void;
}) {
  const [name, setName] = useState(account.display_name);
  const [email, setEmail] = useState(account.email);
  const [phone, setPhone] = useState(account.phone);
  const [busy, setBusy] = useState(false);
  const [blocked, setBlocked] = useState(false);
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy || blocked) return;
    if (
      Array.from(name).length > 120 ||
      new TextEncoder().encode(email).length > 254 ||
      Array.from(phone).length > 32
    ) {
      toast.add({ type: "error", title: "资料长度超出限制。" });
      return;
    }
    setBusy(true);
    try {
      await updateProfile(account.id, {
        display_name: name,
        email,
        phone,
        profile_version: account.profile_version,
      });
      toast.add({ type: "success", title: "用户资料已更新" });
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
        title: error instanceof Error ? error.message : "更新失败。",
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
          title="编辑用户资料"
          description={`账号：${account.login}。联系方式未验证，不能用于找回密码。`}
        />
        <WorkbenchDrawerBody>
          <div className="max-w-xl space-y-5">
            <div className="space-y-2">
              <Label htmlFor="edit-name">姓名</Label>
              <Input
                id="edit-name"
                value={name}
                maxLength={240}
                disabled={busy || blocked}
                onChange={(e) => setName(e.target.value)}
              />
              <p className="text-xs text-muted-foreground">
                最多 120 个字符，可留空。
              </p>
            </div>
            <div className="space-y-2">
              <Label htmlFor="edit-email">邮箱</Label>
              <Input
                id="edit-email"
                type="email"
                value={email}
                disabled={busy || blocked}
                onChange={(e) => setEmail(e.target.value)}
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="edit-phone">电话</Label>
              <Input
                id="edit-phone"
                type="tel"
                value={phone}
                disabled={busy || blocked}
                onChange={(e) => setPhone(e.target.value)}
              />
              <p className="text-xs text-muted-foreground">
                支持数字、空格、加号、括号和连字符。
              </p>
            </div>
            {blocked && (
              <p
                role="alert"
                className="rounded-xl border bg-muted p-4 text-sm"
              >
                请关闭抽屉并刷新列表，确认最新资料后再操作。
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
            {busy ? "正在保存…" : "保存资料"}
          </Button>
        </WorkbenchDrawerFooter>
      </form>
    </WorkbenchDrawer>
  );
}
