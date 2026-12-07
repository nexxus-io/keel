import { Button } from "@/components/ui/button";
import {
  WorkbenchDrawer,
  WorkbenchDrawerBody,
  WorkbenchDrawerFooter,
  WorkbenchDrawerHeader,
} from "@/components/workbench-drawer";
import { scopeNames, type Role } from "./contract";

export function RoleDetail({ role, close }: { role: Role; close: () => void }) {
  return (
    <WorkbenchDrawer
      open
      onOpenChange={(open) => {
        if (!open) close();
      }}
    >
      <WorkbenchDrawerHeader
        title="角色详情"
        description="以下为本次查询返回的角色信息，信息可能随其他管理员操作而变化。"
      />
      <WorkbenchDrawerBody>
        <dl className="space-y-5 text-sm">
          <div>
            <dt className="text-muted-foreground">角色名称</dt>
            <dd className="mt-1 wrap-anywhere font-medium">{role.name}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">状态</dt>
            <dd className="mt-1">
              {role.enabled ? "启用" : "停用"}
              {role.built_in ? " · 内置角色" : " · 自定义角色"}
            </dd>
          </div>
          <div>
            <dt className="text-muted-foreground">数据范围</dt>
            <dd className="mt-1">
              {scopeNames[role.scope.kind]}
              {role.scope.kind === "custom" && role.scope.include_descendants
                ? "（包含下级）"
                : ""}
            </dd>
          </div>
          {role.scope.kind === "custom" && (
            <div>
              <dt className="text-muted-foreground">指定组织 ID</dt>
              <dd className="mt-2 space-y-1">
                {role.scope.organizations.map((id) => (
                  <p className="wrap-anywhere" key={id}>
                    {id}
                  </p>
                ))}
              </dd>
            </div>
          )}
          <div>
            <dt className="text-muted-foreground">
              功能权限（{role.permissions.length}）
            </dt>
            <dd>
              <ul className="mt-2 space-y-1">
                {role.permissions.map((item) => (
                  <li
                    className="wrap-anywhere rounded-lg bg-muted px-3 py-2"
                    key={item}
                  >
                    {item}
                  </li>
                ))}
              </ul>
            </dd>
          </div>
        </dl>
      </WorkbenchDrawerBody>
      <WorkbenchDrawerFooter>
        <Button variant="outline" onClick={close}>
          关闭
        </Button>
      </WorkbenchDrawerFooter>
    </WorkbenchDrawer>
  );
}
