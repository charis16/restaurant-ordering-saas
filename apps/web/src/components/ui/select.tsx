import * as React from "react";
import { ChevronDown } from "lucide-react";
import { cn } from "@/lib/utils";

/**
 * Native select with one consistent chevron, so the indicator never depends on
 * how the browser paints its own arrow. The wrapper owns sizing (pass width,
 * flex, or max-width classes to it) and the control always fills the wrapper.
 * `selectClassName` restyles the control itself — radius, surface, padding —
 * which the iOS sheets use without touching every other select.
 */
function Select({
  className,
  selectClassName,
  children,
  ...props
}: React.ComponentProps<"select"> & { selectClassName?: string }) {
  return (
    <div data-slot="select" className={cn("relative", className)}>
      <select
        className={cn(
          "peer h-8 w-full min-w-0 appearance-none rounded-lg border border-input bg-background py-1 pr-8 pl-2.5 text-base transition-colors outline-none focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/30 disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-3 aria-invalid:ring-destructive/20 md:text-sm",
          selectClassName,
        )}
        {...props}
      >
        {children}
      </select>
      <ChevronDown
        aria-hidden
        className="pointer-events-none absolute top-1/2 right-2.5 size-3.5 -translate-y-1/2 text-muted-foreground peer-disabled:opacity-50"
      />
    </div>
  );
}

export { Select };
