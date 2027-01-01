"use client";

import {
  LoaderCircle,
  Plus,
  SlidersHorizontal,
  UtensilsCrossed,
} from "lucide-react";

import { Button } from "@/components/ui/button";
import type { CartRelatedItem, PublicMenuItem } from "@/lib/api/types";
import { formatCurrency } from "@/lib/format";

/**
 * Shared recommendation cards. One server source — the location's related menu
 * (GET /public/locations/:token/cart/related) — feeds two surfaces: the cart's
 * cross-restaurant "Mungkin Kamu Juga Suka" row and each restaurant's own
 * "Rekomendasi <restaurant>" row on the menu. The card keeps one add path: an
 * option-less item is added straight to the cart, an item with options opens
 * the configuration sheet — the caller decides which from `hasOptions`.
 */

/** Builds the item view the configuration sheet and the add path expect. */
export function toMenuItem(item: CartRelatedItem): PublicMenuItem {
  return {
    id: item.menuItemId,
    name: item.name,
    description: item.description,
    priceAmount: item.priceAmount,
    imageUrl: item.imageUrl,
    outletId: item.outletId,
    outletName: item.outletName,
    hasOptions: item.hasOptions,
  };
}

type Props = {
  items: CartRelatedItem[];
  onSelect: (item: PublicMenuItem) => void;
  /** menuItemId whose add is in flight; its card shows a spinner meanwhile. */
  pendingId?: string | null;
  /** Freezes every card while the surface cannot accept an add (no session). */
  disabled?: boolean;
  /** Names each card's restaurant. Off inside a single restaurant's section. */
  showOutlet?: boolean;
};

/** One horizontal, snap-scrolling row of iOS recommendation cards. */
export function RecommendationRow({
  items,
  onSelect,
  pendingId = null,
  disabled = false,
  showOutlet = false,
}: Props) {
  return (
    <ul className="-mx-page-margin flex snap-x snap-mandatory scroll-px-page-margin [scrollbar-width:none] gap-gutter-md overflow-x-auto px-page-margin pb-gutter-xs [&::-webkit-scrollbar]:hidden">
      {items.map((item) => {
        const pending = pendingId === item.menuItemId;
        return (
          <li key={item.menuItemId} className="w-44 shrink-0 snap-start">
            <article className="flex h-full flex-col justify-between gap-gutter-md rounded-md bg-card p-gutter-md shadow-sm">
              <div className="flex flex-col gap-gutter-sm">
                <div className="flex h-28 w-full items-center justify-center overflow-hidden rounded bg-muted">
                  {item.imageUrl ? (
                    // eslint-disable-next-line @next/next/no-img-element
                    <img
                      src={item.imageUrl}
                      alt=""
                      className="size-full object-cover"
                    />
                  ) : (
                    <UtensilsCrossed
                      className="size-5 text-muted-foreground"
                      aria-hidden
                    />
                  )}
                </div>
                <header className="flex flex-col gap-gutter-xs">
                  {showOutlet ? (
                    <span className="truncate text-label-sm text-muted-foreground">
                      {item.outletName}
                    </span>
                  ) : null}
                  <h3 className="line-clamp-2 text-title-md text-foreground">
                    {item.name}
                  </h3>
                  <p className="text-body-sm text-muted-foreground tabular-nums">
                    {formatCurrency(item.priceAmount)}
                  </p>
                </header>
              </div>
              <Button
                type="button"
                size="lg"
                variant="secondary"
                className="w-full rounded-full px-gutter-md text-label-md"
                disabled={disabled || pending}
                onClick={() => onSelect(toMenuItem(item))}
              >
                {pending ? (
                  <LoaderCircle className="animate-spin" aria-hidden />
                ) : item.hasOptions ? (
                  <SlidersHorizontal aria-hidden />
                ) : (
                  <Plus aria-hidden />
                )}
                {item.hasOptions ? "Pilih Opsi" : "Tambah"}
              </Button>
            </article>
          </li>
        );
      })}
    </ul>
  );
}
