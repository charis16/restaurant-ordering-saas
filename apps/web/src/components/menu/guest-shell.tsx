"use client";

import { useEffect, useState, type ReactNode } from "react";
import Link from "next/link";
import { ChevronLeft } from "lucide-react";

import { GuestBrand } from "@/components/branding/platform-brand";
import { cn } from "@/lib/utils";

/**
 * Shared customer chrome for the QR flow (menu, cart, order status). It paints
 * the iOS grouped canvas and keeps the narrow, mobile-first column identical
 * across routes so the screens never drift apart.
 *
 * `nav` is the sticky translucent navigation bar — see `GuestNavBar`; the
 * screens whose title or trailing action depends on their own state (cart,
 * order status) render it themselves. `footer` is a fixed bottom surface (the
 * menu's floating cart dock, the cart's checkout bar) and reserves the room it
 * needs, so the last section is never hidden behind it.
 */
export function GuestShell({
  nav,
  footer,
  children,
}: {
  nav?: ReactNode;
  footer?: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className="ios-surface min-h-svh bg-background text-foreground">
      <div
        className={cn(
          "mx-auto flex min-h-svh w-full max-w-md flex-col",
          footer && "pb-28",
        )}
      >
        {nav}
        <main className="flex flex-1 flex-col gap-section px-page-margin pt-gutter-md pb-gutter-xl">
          {children}
        </main>
      </div>
      {footer}
    </div>
  );
}

/**
 * Scroll distance past which the bar collapses into its compact title row.
 * `GuestLargeTitle` reads the same signal, so the large table title fades out
 * exactly as the bar's compact one fades in.
 */
const COMPACT_SCROLL_OFFSET = 44;

/** True once the page is scrolled past the large title the bar replaces. */
function useScrolledPast(offset: number): boolean {
  const [scrolled, setScrolled] = useState(false);

  useEffect(() => {
    function sync() {
      const next = window.scrollY > offset;
      setScrolled((previous) => (previous === next ? previous : next));
    }
    sync();
    window.addEventListener("scroll", sync, { passive: true });
    return () => window.removeEventListener("scroll", sync);
  }, [offset]);

  return scrolled;
}

/**
 * The large title the bar collapses into: the table and where it sits, in the
 * flow of the screen rather than in the bar. It only fades out — the room it
 * occupies is kept, so the collapse never shifts the content below it.
 */
export function GuestLargeTitle({
  title,
  subtitle,
}: {
  title: string;
  subtitle?: string;
}) {
  const scrolled = useScrolledPast(COMPACT_SCROLL_OFFSET);

  return (
    <div
      className={cn(
        "flex flex-col gap-gutter-xs transition-opacity duration-200 ease-state-change",
        scrolled && "opacity-0",
      )}
    >
      <h1 className="text-display-lg-mobile text-balance text-foreground">
        {title}
      </h1>
      {subtitle ? (
        <p className="text-body-md text-muted-foreground">{subtitle}</p>
      ) : null}
    </div>
  );
}

/**
 * The sticky navigation bar, in two shapes. Without `backHref` it is the brand
 * bar: the mark and the product name, with the "Dine-in" pill as `trailing`.
 * Given a `title` it swaps in the table the guest is ordering at, in the brand
 * row's own place, once the large title has scrolled away — so the table stays
 * named without the bar growing. With `backHref` it is a screen bar: a back
 * link, the centred screen title, and the `trailing` slot (an item count, a
 * refresh button, …).
 *
 * The brand bar is one row tall — `pt-gutter-md` + `min-h-8` + `pb-gutter-sm`,
 * the design's 52px — whether or not the table is showing: the two share a
 * single grid cell and only their visibility changes. The swap therefore never
 * moves anything below it, and the menu's search field — and any anchored
 * section — can pin to that one reliable height (`top-13`).
 */
export function GuestNavBar({
  backHref,
  backLabel = "Menu",
  title,
  subtitle,
  trailing,
}: {
  backHref?: string;
  /** Label for the back link; defaults to "Menu". */
  backLabel?: string;
  /** The screen's own title: the brand bar's compact row, or the centre of a screen bar. */
  title?: string;
  /** Brand-bar only: the location label, set beside the table name. */
  subtitle?: string;
  trailing?: ReactNode;
}) {
  const brandBar = backHref == null;
  const scrolled = useScrolledPast(COMPACT_SCROLL_OFFSET);

  return (
    <header
      className={cn(
        "sticky top-0 z-30 border-b border-border/30 bg-background/85 backdrop-blur-md",
        // The bar's own padding lives here, not on the row below it: with the
        // default border-box sizing, `min-h-8` on the padded element measures
        // the whole box and the 32px row would silently collapse.
        brandBar && "px-page-margin pt-gutter-md pb-gutter-sm",
      )}
    >
      {brandBar ? (
        <div className="grid min-h-8 grid-cols-1 items-center">
          <div
            className={cn(
              "col-start-1 row-start-1 flex items-center justify-between gap-gutter-sm transition-opacity duration-200 ease-state-change",
              scrolled && "opacity-0",
            )}
          >
            <GuestBrand />
            {trailing}
          </div>
          {title ? (
            <div
              className={cn(
                "col-start-1 row-start-1 flex items-baseline justify-between gap-gutter-md transition-opacity duration-200 ease-state-change",
                !scrolled && "opacity-0",
              )}
            >
              <span className="min-w-0 truncate text-headline-md text-foreground">
                {title}
              </span>
              {subtitle ? (
                <span className="min-w-0 shrink-0 truncate text-body-sm text-muted-foreground">
                  {subtitle}
                </span>
              ) : null}
            </div>
          ) : null}
        </div>
      ) : (
        <div className="grid min-h-10 grid-cols-[1fr_auto_1fr] items-center gap-gutter-sm px-page-margin py-gutter-sm">
          <Link
            href={backHref}
            className="inline-flex items-center gap-gutter-xs rounded-sm text-body-lg text-primary transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-60"
          >
            <ChevronLeft className="size-5" aria-hidden />
            {backLabel}
          </Link>
          {title ? (
            <span className="truncate text-headline-md text-foreground">
              {title}
            </span>
          ) : (
            <span aria-hidden />
          )}
          <div className="flex min-w-0 justify-end">{trailing}</div>
        </div>
      )}
    </header>
  );
}
