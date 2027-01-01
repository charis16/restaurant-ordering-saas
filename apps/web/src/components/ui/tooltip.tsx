import * as React from "react";
import { Tooltip as TooltipPrimitive } from "@base-ui/react/tooltip";

/**
 * Hover/focus hint for icon-only controls, which have no room for a visible
 * label. Base UI renders the popup in a portal (never clipped by its card) and
 * links it to the trigger, so the hint is also announced to assistive tech —
 * keep the trigger's own `aria-label`. Single label prop, so callers do not
 * have to compose the parts.
 */
function Tooltip({
  label,
  side = "top",
  children,
}: {
  label: string;
  /** Where the hint appears relative to its trigger. The collapsed sidebar
   * rail points right, into the page rather than over its own icons. */
  side?: React.ComponentProps<typeof TooltipPrimitive.Positioner>["side"];
  children: React.ReactElement;
}) {
  return (
    <TooltipPrimitive.Root>
      <TooltipPrimitive.Trigger render={children} delay={200} />
      <TooltipPrimitive.Portal>
        <TooltipPrimitive.Positioner side={side} sideOffset={6}>
          <TooltipPrimitive.Popup className="z-50 rounded-md border bg-popover px-2 py-1 text-xs font-medium text-popover-foreground shadow-md">
            {label}
          </TooltipPrimitive.Popup>
        </TooltipPrimitive.Positioner>
      </TooltipPrimitive.Portal>
    </TooltipPrimitive.Root>
  );
}

export { Tooltip };
