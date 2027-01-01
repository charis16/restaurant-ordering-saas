"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { ShoppingBag } from "lucide-react";

import { formatCurrency } from "@/lib/format";
import { cn } from "@/lib/utils";

/**
 * The fixed bottom cart dock on the QR menu. It exists only while the guest
 * cart holds something, and moves itself in and out with the shared surface
 * motion: the first item slides it up from the bottom edge, and an emptied cart
 * slides it back down before it leaves the layout.
 *
 * The presence logic lives here, not in the page: keeping a card through its
 * exit means staying mounted for a beat after the cart is already empty, which
 * is a detail of this component rather than of the ordering flow.
 */

/** Exit duration in ms — kept in step with the `duration-200` class below. */
const EXIT_MS = 200;

const REDUCED_MOTION_QUERY = "(prefers-reduced-motion: reduce)";

/** Whether the visitor asked for reduced motion (safe during SSR and in jsdom). */
function prefersReducedMotion(): boolean {
  return (
    typeof window !== "undefined" &&
    typeof window.matchMedia === "function" &&
    window.matchMedia(REDUCED_MOTION_QUERY).matches
  );
}

type Phase = "hidden" | "shown" | "exiting";

export function GuestCartDock({
  visible,
  itemCount,
  totalAmount,
  href,
}: {
  /** True while the cart holds at least one item; drives the in/out motion. */
  visible: boolean;
  itemCount: number;
  totalAmount: number;
  /** The cart route the whole surface links to. */
  href: string;
}) {
  const [phase, setPhase] = useState<Phase>(visible ? "shown" : "hidden");
  const [lastVisible, setLastVisible] = useState(visible);

  // Enter on the first item, leave once the cart empties again. Adjusting during
  // render (React's recommended way to react to a prop change, no effect) keeps
  // the entrance from ever being replayed by an unrelated re-render, and leaves
  // no cascading state update behind.
  if (visible !== lastVisible) {
    setLastVisible(visible);
    if (visible) {
      setPhase("shown");
    } else if (phase === "shown") {
      setPhase(prefersReducedMotion() ? "hidden" : "exiting");
    }
  }

  // Drop out of the layout once the exit has played, so a leaving dock stops
  // catching taps. Refilling the cart clears this timer and revives the dock.
  useEffect(() => {
    if (phase !== "exiting") return;
    const timer = window.setTimeout(() => setPhase("hidden"), EXIT_MS);
    return () => window.clearTimeout(timer);
  }, [phase]);

  if (phase === "hidden") return null;

  const exiting = phase === "exiting";

  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-0 z-30 mx-auto max-w-md px-page-margin pt-gutter-sm pb-gutter-lg">
      <Link
        href={href}
        aria-hidden={exiting}
        tabIndex={exiting ? -1 : undefined}
        className={cn(
          "flex items-center justify-between gap-gutter-md rounded-lg border border-border/30 bg-card/90 px-gutter-lg py-gutter-md shadow-lg backdrop-blur-md outline-none focus-visible:ring-3 focus-visible:ring-ring/50 motion-reduce:animate-none",
          exiting
            ? "pointer-events-none animate-out duration-200 ease-surface-exit fill-mode-forwards fade-out slide-out-to-bottom-4"
            : "pointer-events-auto animate-in duration-300 ease-surface-enter fade-in slide-in-from-bottom-4",
        )}
      >
        <span className="flex min-w-0 items-center gap-gutter-md">
          <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-muted">
            <ShoppingBag className="size-5 text-muted-foreground" aria-hidden />
          </span>
          <span className="flex min-w-0 flex-col">
            <span className="text-label-md text-foreground">
              {itemCount} item di keranjang
            </span>
            <span className="text-body-sm text-muted-foreground tabular-nums">
              {formatCurrency(totalAmount)}
            </span>
          </span>
        </span>
        <span className="inline-flex min-h-11 shrink-0 items-center justify-center rounded-full bg-primary px-gutter-lg py-gutter-sm text-label-md text-primary-foreground">
          Lihat Keranjang
        </span>
      </Link>
    </div>
  );
}
