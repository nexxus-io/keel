import * as React from "react"
import { cn } from "cn"

function RequiredMark() {
  return <span data-slot="required-mark" aria-hidden="true" className="text-destructive">*</span>
}

function Label({ className, children, required, ...props }: React.ComponentProps<"label"> & { required?: boolean }) {
  return (
    <label
      data-slot="label"
      className={cn(
        "flex items-center gap-0 text-sm leading-none font-medium select-none group-data-[disabled=true]:pointer-events-none group-data-[disabled=true]:opacity-50 peer-disabled:cursor-not-allowed peer-disabled:opacity-50",
        className
      )}
      {...props}
    >
      {children}
      {required && <RequiredMark />}
    </label>
  )
}

export { Label, RequiredMark }
