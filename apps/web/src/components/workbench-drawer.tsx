import type { ComponentProps, ReactNode, Ref } from "react"
import { cn } from "cn"
import { Drawer, DrawerContent, DrawerDescription, DrawerFooter, DrawerHeader, DrawerTitle } from "@/components/ui/drawer"

type WorkbenchDrawerProps = Pick<ComponentProps<typeof Drawer>, "open" | "onOpenChange" | "onOpenChangeComplete">
  & Pick<ComponentProps<typeof DrawerContent>, "initialFocus" | "finalFocus" | "children">

export function WorkbenchDrawer({ children, initialFocus, finalFocus, ...props }: WorkbenchDrawerProps) {
  return (
    <Drawer swipeDirection="right" {...props}>
      <DrawerContent
        initialFocus={initialFocus}
        finalFocus={finalFocus}
        className="@container/drawer w-[calc(100%-1rem)] rounded-2xl border shadow-xl duration-250 starting:transform-(--closed-transform) after:hidden data-ending-style:duration-250 motion-reduce:transition-none [--drawer-inset:0.5rem] data-[swipe-direction=right]:rounded-l-2xl xl:w-1/2"
      >
        {children}
      </DrawerContent>
    </Drawer>
  )
}

export function WorkbenchDrawerHeader({ title, description, titleRef }: {
  title: ReactNode
  description?: ReactNode
  titleRef?: Ref<HTMLHeadingElement>
}) {
  return (
    <DrawerHeader className="border-b px-5 py-4">
      <DrawerTitle ref={titleRef} tabIndex={-1} className="text-lg font-semibold wrap-anywhere outline-none">{title}</DrawerTitle>
      {description && <DrawerDescription>{description}</DrawerDescription>}
    </DrawerHeader>
  )
}

export function WorkbenchDrawerBody({ className, ...props }: ComponentProps<"div">) {
  return <div className={cn("min-h-0 flex-1 space-y-5 overflow-y-auto overscroll-contain p-5", className)} {...props} />
}

export function WorkbenchDrawerFooter({ className, ...props }: ComponentProps<typeof DrawerFooter>) {
  return <DrawerFooter className={cn("flex-row items-center justify-between border-t bg-popover px-5 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))]", className)} {...props} />
}
