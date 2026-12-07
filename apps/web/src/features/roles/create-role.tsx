import { useEffect, useRef, useState, type FormEvent } from "react";
import { WriteOutcomeUnknown } from "@/auth/session";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label, RequiredMark } from "@/components/ui/label";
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
import { createRole, reviseRole, RoleConflict } from "./api";
import { scopeNames, type PermissionDefinition, type Role } from "./contract";

type ScopeKind = Role["scope"]["kind"];
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

export function CreateRole({
  definitions,
  role,
  close,
  created,
}: {
  definitions: PermissionDefinition[];
  role?: Role;
  close: () => void;
  created: () => void;
}) {
  const [name, setName] = useState(role?.name ?? "");
  const [scope, setScope] = useState<ScopeKind>(role?.scope.kind ?? "self");
  const [orgText, setOrgText] = useState(
    role?.scope.organizations.join(", ") ?? "",
  );
  const [descendants, setDescendants] = useState(
    role?.scope.include_descendants ?? false,
  );
  const [selected, setSelected] = useState<string[]>(role?.permissions ?? []);
  const [busy, setBusy] = useState(false);
  const [blocked, setBlocked] = useState(false);
  const [blockedReason, setBlockedReason] = useState("");
  const cancelButton = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (blocked && !busy) cancelButton.current?.focus();
  }, [blocked, busy]);
  const known = new Set(definitions.map((item) => item.code));
  const inactive = (role?.permissions ?? []).filter((code) => !known.has(code));
  const retainingInactive = inactive.some((code) => selected.includes(code));
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy || blocked) return;
    const organizations =
      scope === "custom" ? orgText.split(/[\s,，]+/).filter(Boolean) : [];
    if (
      !name.trim() ||
      Array.from(name.trim()).length > 180 ||
      selected.length < 1 ||
      selected.length > 1000 ||
      (scope === "custom" &&
        (organizations.length < 1 ||
          organizations.length > 1000 ||
          new Set(organizations).size !== organizations.length ||
          !organizations.every((id) => uuid.test(id))))
    ) {
      toast.add({ type: "error", title: "请检查角色名称、权限和组织 ID。" });
      return;
    }
    setBusy(true);
    try {
      const input = {
        name: name.trim(),
        permissions: selected,
        scope: {
          kind: scope,
          organizations,
          include_descendants: scope === "custom" && descendants,
        },
      };
      if (role) await reviseRole(role, input);
      else await createRole(input);
      toast.add({ type: "success", title: role ? "角色已更新" : "角色已创建" });
      close();
      created();
    } catch (error) {
      if (
        error instanceof WriteOutcomeUnknown ||
        error instanceof RoleConflict
      ) {
        setBlocked(true);
        setBlockedReason(error.message);
      }
      toast.add({
        type: "error",
        title: error instanceof Error ? error.message : "创建失败。",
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
          title={role ? "编辑角色" : "新建角色"}
          description="只可授予当前账号有权授予的权限和数据范围；保存时服务端会重新校验。"
        />
        <WorkbenchDrawerBody>
          <div className="max-w-xl space-y-6">
            <div className="space-y-2">
              <Label htmlFor="role-name" required>
                角色名称
              </Label>
              <Input
                id="role-name"
                value={name}
                onChange={(e) => setName(e.target.value)}
                required
                disabled={busy || blocked}
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="role-scope" required>
                数据范围
              </Label>
              <Select
                value={scope}
                onValueChange={(value) => {
                  if (value) setScope(value as ScopeKind);
                }}
                disabled={busy || blocked || retainingInactive}
              >
                <SelectTrigger
                  id="role-scope"
                  className="w-full"
                  aria-required="true"
                >
                  <SelectValue>{scopeNames[scope]}</SelectValue>
                </SelectTrigger>
                <SelectContent>
                  {(Object.keys(scopeNames) as ScopeKind[]).map((kind) => (
                    <SelectItem key={kind} value={kind}>
                      {scopeNames[kind]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            {scope === "custom" && (
              <div className="space-y-3">
                <Label htmlFor="role-orgs" required>
                  组织 ID
                </Label>
                <Input
                  id="role-orgs"
                  value={orgText}
                  onChange={(e) => setOrgText(e.target.value)}
                  required
                  disabled={busy || blocked || retainingInactive}
                  placeholder="多个 ID 用逗号或空格分隔"
                />
                <p className="text-xs text-muted-foreground">
                  填写有效且启用的组织 ID；最多 1000 个。
                </p>
                <div className="flex items-center gap-3">
                  <Checkbox
                    id="role-descendants"
                    aria-label="包含下级组织"
                    checked={descendants}
                    onCheckedChange={setDescendants}
                    disabled={busy || blocked || retainingInactive}
                  />
                  <Label htmlFor="role-descendants">包含下级组织</Label>
                </div>
              </div>
            )}
            <fieldset
              className="space-y-3"
              disabled={busy || blocked}
              aria-required="true"
            >
              <legend className="text-sm font-medium">
                功能权限
                <RequiredMark />
              </legend>
              <p className="text-xs text-muted-foreground">
                至少选择一项。依赖权限由服务端自动补充；不属于可授予范围的组合会被拒绝。
              </p>
              {inactive.length > 0 && (
                <div className="space-y-3 rounded-xl border p-4">
                  <p className="text-sm">
                    以下权限所属模块当前未启用，原样保留时不能修改数据范围。取消勾选会移除该权限。
                  </p>
                  {inactive.map((code) => (
                    <div className="flex items-center gap-3" key={code}>
                      <Checkbox
                        id={`inactive-${code}`}
                        aria-label={`保留未注册权限 ${code}`}
                        checked={selected.includes(code)}
                        onCheckedChange={(checked) =>
                          setSelected((current) =>
                            checked
                              ? [...current, code]
                              : current.filter((item) => item !== code),
                          )
                        }
                      />
                      <Label
                        htmlFor={`inactive-${code}`}
                        className="wrap-anywhere"
                      >
                        {code}
                      </Label>
                    </div>
                  ))}
                </div>
              )}
              <div className="space-y-3 rounded-xl border p-4">
                {definitions.map((item) => (
                  <div className="flex items-start gap-3" key={item.code}>
                    <Checkbox
                      id={`permission-${item.code}`}
                      aria-label={item.code}
                      checked={selected.includes(item.code)}
                      onCheckedChange={(checked) =>
                        setSelected((current) =>
                          checked
                            ? [...current, item.code]
                            : current.filter((code) => code !== item.code),
                        )
                      }
                    />
                    <div className="min-w-0 space-y-1">
                      <Label
                        htmlFor={`permission-${item.code}`}
                        className="wrap-anywhere leading-5"
                      >
                        {item.code}
                      </Label>
                      {item.requires.length > 0 && (
                        <p className="wrap-anywhere text-xs text-muted-foreground">
                          依赖：{item.requires.join("、")}
                        </p>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            </fieldset>
            {blocked && (
              <p
                role="alert"
                className="rounded-xl border bg-muted p-4 text-sm"
              >
                {blockedReason} 请关闭窗口并刷新列表，确认角色最新状态后再操作。
              </p>
            )}
          </div>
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
          <Button type="submit" disabled={busy || blocked}>
            {busy ? "正在保存…" : role ? "保存角色" : "创建角色"}
          </Button>
        </WorkbenchDrawerFooter>
      </form>
    </WorkbenchDrawer>
  );
}
