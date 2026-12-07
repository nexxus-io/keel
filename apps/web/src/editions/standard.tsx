import { App } from "@/app";
import { Toaster } from "@/components/ui/toast";
import type { BusinessRoutes } from "@/workbench/routes";

export type { BusinessRoutes } from "@/workbench/routes";

export function StandardApp({ businessRoutes }: { businessRoutes?: BusinessRoutes }) {
  return <Toaster><App businessRoutes={businessRoutes} /></Toaster>;
}
