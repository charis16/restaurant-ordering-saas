"use client";

import { Minus, Plus } from "lucide-react";

/**
 * Compact numeric stepper shared by the configuration sheet (pick a quantity
 * before adding) and the cart (adjust a line). Bounds mirror the server's own
 * `quantity` validation (1–99) so the UI can never send an out-of-range value.
 * It is the iOS pill: a grey track with two white, softly raised buttons.
 */
export function QuantityStepper({
  value,
  onChange,
  min = 1,
  max = 99,
  label,
  disabled,
}: {
  value: number;
  onChange: (value: number) => void;
  min?: number;
  max?: number;
  /** Names the thing being counted, e.g. an item name, for the a11y labels. */
  label: string;
  disabled?: boolean;
}) {
  const button =
    "flex size-7 items-center justify-center rounded-full bg-card text-foreground shadow-sm transition-opacity outline-none active:opacity-70 focus-visible:ring-3 focus-visible:ring-ring/50 disabled:opacity-40";

  return (
    <div className="inline-flex items-center gap-gutter-sm rounded-full bg-muted p-gutter-xs">
      <button
        type="button"
        aria-label={`Kurangi ${label}`}
        disabled={disabled || value <= min}
        onClick={() => onChange(Math.max(min, value - 1))}
        className={button}
      >
        <Minus className="size-3.5" aria-hidden />
      </button>
      <span className="min-w-4 text-center text-label-md tabular-nums">
        {value}
      </span>
      <button
        type="button"
        aria-label={`Tambah ${label}`}
        disabled={disabled || value >= max}
        onClick={() => onChange(Math.min(max, value + 1))}
        className={button}
      >
        <Plus className="size-3.5" aria-hidden />
      </button>
    </div>
  );
}
