import { useContext } from "react";
import { BrandContext } from "./brand-context";

export function Brand({ compact = false }: { compact?: boolean }) {
  const brand = useContext(BrandContext);
  return (
    <div className="flex items-center gap-3">
      <img src={brand.logo} alt="" className="size-10 rounded-xl" />
      <div>
        <div className="text-base font-semibold tracking-wide">
          {brand.name}
        </div>
        {!compact && brand.subtitle && (
          <div className="text-xs text-muted-foreground">
            {brand.subtitle}
          </div>
        )}
      </div>
    </div>
  );
}
