import { toast } from "@/components/ui/toast";

export function notify(error: unknown) {
  toast.add({
    type: "error",
    title: error instanceof Error ? error.message : "操作暂时无法完成。",
  });
}
