import { useEffect, useRef, useState, type FormEvent } from "react";
import { WriteOutcomeUnknown } from "@/auth/session";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { toast } from "@/components/ui/toast";
import {
  WorkbenchDrawer,
  WorkbenchDrawerBody,
  WorkbenchDrawerFooter,
  WorkbenchDrawerHeader,
} from "@/components/workbench-drawer";
import { createUnit, OrganizationConflict, updateUnit } from "./api";
import { kindNames, uuid, type Kind, type Unit } from "./contract";

export function UnitForm({
  unit,
  mode,
  close,
  refresh,
}: {
  unit: Unit;
  mode: "create" | "edit";
  close: () => void;
  refresh: () => void;
}) {
  const [name, setName] = useState(mode === "edit" ? unit.name : "");
  const [kind, setKind] = useState<Kind>(
    mode === "edit" ? unit.kind : "department",
  );
  const [description, setDescription] = useState(
    mode === "edit" ? unit.description : "",
  );
  const [move, setMove] = useState(false);
  const [parent, setParent] = useState("");
  const [review, setReview] = useState(false);
  const [busy, setBusy] = useState(false);
  const [blocked, setBlocked] = useState("");
  const cancelButton = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (blocked && !busy) cancelButton.current?.focus();
  }, [blocked, busy]);
  const isRoot = !unit.parent_hidden && unit.parent_id === "";
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy || blocked) return;
    if (
      !name.trim() ||
      Array.from(name.trim()).length > 120 ||
      Array.from(description).length > 500 ||
      (move && (!uuid.test(parent.trim()) || parent.trim() === unit.id))
    ) {
      toast.add({
        type: "error",
        title: "请检查组织名称、说明和目标上级 ID。",
      });
      return;
    }
    if (mode === "edit" && move && !review) {
      setReview(true);
      return;
    }
    setBusy(true);
    try {
      const input = { name: name.trim(), kind, description };
      if (mode === "create") await createUnit(unit, input);
      else await updateUnit(unit, input, move ? parent.trim() : undefined);
      toast.add({
        type: "success",
        title: mode === "create" ? "组织已创建" : "组织已更新",
      });
      close();
      refresh();
    } catch (err) {
      if (
        err instanceof OrganizationConflict ||
        err instanceof WriteOutcomeUnknown
      )
        setBlocked(err.message);
      toast.add({
        type: "error",
        title: err instanceof Error ? err.message : "组织操作失败。",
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
      <form onSubmit={submit} className="flex min-h-0 flex-1 flex-col">
        <WorkbenchDrawerHeader
          title={
            review
              ? "确认移动组织"
              : mode === "create"
                ? "新增下级组织"
                : "编辑组织"
          }
          description={
            mode === "create"
              ? `上级：${unit.name}（${unit.id}）`
              : `组织：${unit.name}（${unit.id}）`
          }
        />
        <WorkbenchDrawerBody>
          {review ? (
            <div className="space-y-3 text-sm">
              <p>
                确定将组织“{unit.name}”及其下级移动至上级 ID：
                <span className="wrap-anywhere font-medium">
                  {parent.trim()}
                </span>
                ？
              </p>
              <p>
                移动可能改变成员和角色的数据访问范围。服务端会重新校验权限及相关影响。
              </p>
            </div>
          ) : (
            <div className="max-w-xl space-y-5">
              <div className="space-y-2">
                <Label htmlFor="unit-name" required>
                  组织名称
                </Label>
                <Input
                  id="unit-name"
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  disabled={busy || !!blocked}
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="unit-kind" required>
                  组织类型
                </Label>
                <Select
                  value={kind}
                  onValueChange={(value) => {
                    if (value) setKind(value as Kind);
                  }}
                  disabled={busy || !!blocked || (mode === "edit" && isRoot)}
                >
                  <SelectTrigger
                    id="unit-kind"
                    className="w-full"
                    aria-required="true"
                  >
                    <SelectValue>{kindNames[kind]}</SelectValue>
                  </SelectTrigger>
                  <SelectContent>
                    {(Object.keys(kindNames) as Kind[]).map((value) => (
                      <SelectItem value={value} key={value}>
                        {kindNames[value]}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {mode === "edit" && isRoot && (
                  <p className="text-xs text-muted-foreground">
                    根组织类型固定为公司。
                  </p>
                )}
              </div>
              <div className="space-y-2">
                <Label htmlFor="unit-description">说明</Label>
                <Textarea
                  id="unit-description"
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  disabled={busy || !!blocked}
                />
                <p className="text-xs text-muted-foreground">
                  最多 500 个字符，可留空。
                </p>
              </div>
              {mode === "edit" && (
                <div className="space-y-3">
                  <div className="flex items-center gap-3">
                    <Checkbox
                      id="move-unit"
                      aria-label="更换上级组织"
                      checked={move}
                      onCheckedChange={setMove}
                      disabled={busy || !!blocked || !unit.can_move}
                    />
                    <Label htmlFor="move-unit">更换上级组织</Label>
                  </div>
                  {!unit.can_move && (
                    <p className="text-xs text-muted-foreground">
                      根组织不能移动，或当前账号没有全局移动权限。
                    </p>
                  )}
                  {move && (
                    <div className="space-y-2">
                      <Label htmlFor="unit-parent" required>
                        目标上级组织 ID
                      </Label>
                      <Input
                        id="unit-parent"
                        required
                        value={parent}
                        onChange={(e) => setParent(e.target.value)}
                        disabled={busy || !!blocked}
                        placeholder="组织 UUID"
                      />
                      <p className="text-xs text-muted-foreground">
                        只在明确选择更换时提交上级，现有上级不可见时也可保留。
                      </p>
                    </div>
                  )}
                </div>
              )}
            </div>
          )}
          {blocked && (
            <p
              role="alert"
              className="mt-5 rounded-xl border bg-muted p-4 text-sm"
            >
              {blocked} 请关闭窗口并刷新列表，核实状态后再操作。
            </p>
          )}
        </WorkbenchDrawerBody>
        <WorkbenchDrawerFooter>
          <Button
            ref={cancelButton}
            type="button"
            variant="outline"
            disabled={busy}
            onClick={close}
          >
            取消
          </Button>
          <div className="flex gap-2">
            {review && (
              <Button
                type="button"
                variant="outline"
                disabled={busy || !!blocked}
                onClick={() => setReview(false)}
              >
                返回修改
              </Button>
            )}
            <Button type="submit" disabled={busy || !!blocked}>
              {busy
                ? "正在保存…"
                : review
                  ? "确认移动"
                  : mode === "create"
                    ? "创建组织"
                    : move
                  ? "核对移动信息"
                      : "保存组织"}
            </Button>
          </div>
        </WorkbenchDrawerFooter>
      </form>
    </WorkbenchDrawer>
  );
}
