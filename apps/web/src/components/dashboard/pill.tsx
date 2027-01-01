import { cn } from "@/lib/utils";

/**
 * Emphases for the dashboard's non-interactive status pill. They mirror the
 * Stitch design system: "tonal" for the active/in-progress default, "neutral"
 * for a settled or inactive state, "error" for a rejected/blocked state,
 * "warning" for work still in the kitchen and "success" for ready to serve.
 */
export type PillTone = "tonal" | "neutral" | "error" | "warning" | "success";

const TONES: Record<PillTone, string> = {
  tonal: "bg-secondary text-primary",
  neutral: "bg-muted text-muted-foreground",
  error: "bg-error-container text-on-error-container",
  warning: "bg-warning-container text-on-warning-container",
  success: "bg-success-container text-on-success-container",
};

/** Small pill used for tenant, outlet, and order status across the dashboard. */
export function Pill({
  tone,
  className,
  children,
}: {
  tone: PillTone;
  className?: string;
  children: React.ReactNode;
}) {
  return (
    <span
      className={cn(
        "shrink-0 rounded-full px-gutter-sm py-gutter-xs text-label-sm",
        TONES[tone],
        className,
      )}
    >
      {children}
    </span>
  );
}
