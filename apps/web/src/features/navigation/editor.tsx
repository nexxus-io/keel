import { useEffect, useRef, useState } from "react";
import { WriteOutcomeUnknown } from "@/auth/session";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { toast } from "@/components/ui/toast";
import {
  WorkbenchDrawer,
  WorkbenchDrawerBody,
  WorkbenchDrawerFooter,
  WorkbenchDrawerHeader,
} from "@/components/workbench-drawer";
import { MenuConflict, updateMenu } from "./api";
import type { ManageEntry } from "./contract";

export function MenuEditor({
  entry,
  close,
  refresh,
}: {
  entry: ManageEntry;
  close: () => void;
  refresh: () => void;
}) {
  const [title, setTitle] = useState(entry.title);
  const [icon, setIcon] = useState(entry.icon);
  const [order, setOrder] = useState(String(entry.order));
  const [hidden, setHidden] = useState(entry.hidden);
  const [busy, setBusy] = useState(false);
  const [blocked, setBlocked] = useState(false);
  const cancel = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (blocked && !busy) cancel.current?.focus();
  }, [blocked, busy]);
  async function save() {
    if (busy || blocked) return;
    const name = title.trim();
    if (
      !name ||
      new TextEncoder().encode(name).length > 240 ||
      /[\0\r\n]/.test(name)
    ) {
      toast.add({ type: "error", title: "菜单名称不能为空且最多 240 字节。" });
      return;
    }
    if (icon && !/^[a-z][a-z0-9-]{0,63}$/.test(icon)) {
      toast.add({
        type: "error",
        title: "图标标识只能包含小写字母、数字及连字符，并以字母开头。",
      });
      return;
    }
    if (
      !/^-?\d+$/.test(order) ||
      !Number.isSafeInteger(Number(order)) ||
      Math.abs(Number(order)) > 100000
    ) {
      toast.add({
        type: "error",
        title: "排序必须是 -100000 至 100000 的整数。",
      });
      return;
    }
    setBusy(true);
    try {
      await updateMenu(entry, {
        title: name,
        icon,
        order: Number(order),
        hidden,
      });
      toast.add({ type: "success", title: "菜单展示配置已更新" });
      close();
      refresh();
    } catch (error) {
      if (
        error instanceof MenuConflict ||
        error instanceof WriteOutcomeUnknown
      ) {
        setBlocked(true);
      }
      toast.add({
        type: "error",
        title: error instanceof Error ? error.message : "保存失败。",
      });
    } finally {
      setBusy(false);
    }
  }
  return (
    <WorkbenchDrawer
      open
      onOpenChange={(open) => {
        if (!open && !busy) close();
      }}
    >
      <WorkbenchDrawerHeader
        title="编辑菜单展示"
        description={`菜单 ID：${entry.id}；模块、路径和权限由模块声明。`}
      />
      <WorkbenchDrawerBody>
        <div className="space-y-5 text-sm">
          <div className="space-y-2">
            <Label htmlFor="menu-title" required>
              菜单名称
            </Label>
            <Input
              id="menu-title"
              required
              value={title}
              onChange={(e) => setTitle(e.target.value)}
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="menu-icon">图标标识</Label>
            <Input
              id="menu-icon"
              value={icon}
              onChange={(e) => setIcon(e.target.value)}
              placeholder="可留空"
            />
            <p className="text-xs text-muted-foreground">
              图标名称按模块约定填写；当前工作台不渲染这些图标。
            </p>
          </div>
          <div className="space-y-2">
            <Label htmlFor="menu-order" required>
              排序
            </Label>
            <Input
              id="menu-order"
              required
              inputMode="numeric"
              value={order}
              onChange={(e) => setOrder(e.target.value)}
            />
            <p className="text-xs text-muted-foreground">
              同级按数值从小到大排列。
            </p>
          </div>
          <div className="flex items-start gap-3">
            <Checkbox
              id="menu-hidden"
              checked={hidden}
              onCheckedChange={(checked) => setHidden(checked === true)}
            />
            <div>
              <Label htmlFor="menu-hidden">隐藏菜单</Label>
              <p className="mt-1 text-xs text-muted-foreground">
                隐藏目录会同时隐藏其子项；隐藏不撤销接口权限。
              </p>
            </div>
          </div>
          {blocked && (
            <p role="alert" className="text-destructive">
              请关闭窗口并刷新菜单，确认实际状态后再操作。
            </p>
          )}
        </div>
      </WorkbenchDrawerBody>
      <WorkbenchDrawerFooter>
        <Button ref={cancel} variant="outline" disabled={busy} onClick={close}>
          取消
        </Button>
        <Button disabled={busy || blocked} onClick={() => void save()}>
          {busy ? "正在保存…" : "保存"}
        </Button>
      </WorkbenchDrawerFooter>
    </WorkbenchDrawer>
  );
}
