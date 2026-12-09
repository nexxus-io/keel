import { App } from "@/app";
import { Toaster } from "@/components/ui/toast";
import type { BusinessRoutes } from "@/workbench/routes";
import { BrandContext, type BrandIdentity } from "@/components/brand-context";

export type { BusinessRoutes } from "@/workbench/routes";
export type { BrandIdentity } from "@/components/brand-context";

export function StandardApp({ businessRoutes, brand }: { businessRoutes?: BusinessRoutes; brand?: BrandIdentity }) {
  const app = <Toaster><App businessRoutes={businessRoutes} /></Toaster>;
  return brand ? <BrandContext.Provider value={brand}>{app}</BrandContext.Provider> : app;
}
