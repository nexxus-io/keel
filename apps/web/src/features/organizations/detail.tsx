import { Button } from "@/components/ui/button";
import {
  WorkbenchDrawer,
  WorkbenchDrawerBody,
  WorkbenchDrawerFooter,
  WorkbenchDrawerHeader,
} from "@/components/workbench-drawer";
import { kindNames, type Unit } from "./contract";

export function UnitDetail({ unit, close }: { unit: Unit; close: () => void }) {
  return (
    <WorkbenchDrawer
      open
      onOpenChange={(open) => {
        if (!open) close();
      }}
    >
      <WorkbenchDrawerHeader
        title="组织详情"
        description="显示本次查询返回的信息，其他管理员的修改可能尚未反映。"
      />
      <WorkbenchDrawerBody>
        <dl className="space-y-5 text-sm">
          <div>
            <dt className="text-muted-foreground">名称</dt>
            <dd className="mt-1 wrap-anywhere">{unit.name}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">组织 ID</dt>
            <dd className="mt-1 wrap-anywhere">{unit.id}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">类型</dt>
            <dd className="mt-1">{kindNames[unit.kind]}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">上级组织</dt>
            <dd className="mt-1 wrap-anywhere">
              {unit.parent_hidden ? "上级不可见" : unit.parent_id || "根组织"}
            </dd>
          </div>
          <div>
            <dt className="text-muted-foreground">说明</dt>
            <dd className="mt-1 whitespace-pre-wrap wrap-anywhere">
              {unit.description || "—"}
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
