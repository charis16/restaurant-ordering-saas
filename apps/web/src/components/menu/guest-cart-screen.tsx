"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  ChevronLeft,
  LoaderCircle,
  MapPin,
  SlidersHorizontal,
  SquarePen,
  Store,
  Trash2,
  UtensilsCrossed,
} from "lucide-react";

import { CartNoteSheet } from "@/components/menu/cart-note-sheet";
import { GuestNavBar, GuestShell } from "@/components/menu/guest-shell";
import { ProductConfigSheet } from "@/components/menu/product-config-sheet";
import { QuantityStepper } from "@/components/menu/quantity-stepper";
import { RecommendationRow } from "@/components/menu/recommendation-row";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import {
  addGuestCartItem,
  fetchGuestCart,
  fetchGuestCartRelated,
  removeGuestCartItem,
  setGuestCartOrderNote,
  updateGuestCartItem,
} from "@/lib/api/public";
import type {
  Cart,
  CartLine,
  CartRelatedItem,
  PublicMenuItem,
} from "@/lib/api/types";
import { MAX_ORDER_NOTE_LENGTH } from "@/lib/api/types";
import { formatCurrency } from "@/lib/format";
import { cn } from "@/lib/utils";

/**
 * The unified cart screen (Phase 5B). One cart per device per ordering
 * location, server-persisted and grouped per restaurant, with per-restaurant
 * subtotals and a grand total. Every mutation goes to the API and the returned
 * cart replaces local state, so the amounts shown are always the server's.
 *
 * The screen is self-contained: given the location token, the device's
 * participant token, and the location label, it owns the cart/related fetch and
 * all edits (quantity, options, item note, order note, remove). A 401 means the
 * dining session expired, which is surfaced with a way back to the menu.
 */

type Load =
  | { status: "loading" }
  | { status: "error"; expired: boolean; message: string }
  | { status: "ready"; cart: Cart };

type Props = {
  locationToken: string;
  participantToken: string;
  /** e.g. "Meja 12" — shown in the cart header (UI-UX: "Cart (unified)"). */
  locationLabel: string;
  /** Back to the unified menu for this location. */
  menuHref: string;
  /**
   * Logo URL per restaurant (outletId → URL) so each cart group shows the
   * restaurant's mark; a missing entry falls back to a generic store icon.
   */
  restaurantLogos?: Record<string, string | undefined>;
};

/** …and from an existing cart line, for editing its options. */
function lineAsMenuItem(line: CartLine): PublicMenuItem {
  return {
    id: line.menuItemId,
    name: line.itemName,
    priceAmount: line.basePriceAmount,
    imageUrl: line.imageUrl,
    outletId: line.outletId,
    outletName: "",
    hasOptions: line.hasOptions,
  };
}

export function GuestCartScreen({
  locationToken,
  participantToken,
  locationLabel,
  menuHref,
  restaurantLogos,
}: Props) {
  const [load, setLoad] = useState<Load>({ status: "loading" });
  const [related, setRelated] = useState<CartRelatedItem[]>([]);
  const [busy, setBusy] = useState<string | null>(null);

  const [orderNoteDraft, setOrderNoteDraft] = useState("");
  const [editingOptions, setEditingOptions] = useState<CartLine | null>(null);
  const [editingNote, setEditingNote] = useState<CartLine | null>(null);
  const [adding, setAdding] = useState<PublicMenuItem | null>(null);

  const router = useRouter();
  const toast = useToast();
  const [submitting, setSubmitting] = useState(false);
  // The order-note field is seeded from the server cart once; a later refetch
  // must not discard what the customer typed.
  const noteSeededRef = useRef(false);

  const refreshRelated = useCallback(async () => {
    try {
      setRelated(await fetchGuestCartRelated(locationToken, participantToken));
    } catch {
      // Recommendations are supplementary; a failure just hides the carousel.
      setRelated([]);
    }
  }, [locationToken, participantToken]);

  useEffect(() => {
    let cancelled = false;

    void (async () => {
      try {
        const cart = await fetchGuestCart(locationToken, participantToken);
        if (cancelled) return;
        if (!noteSeededRef.current) {
          noteSeededRef.current = true;
          setOrderNoteDraft(cart.orderNote ?? "");
        }
        setLoad({ status: "ready", cart });
        void refreshRelated();
      } catch (cause) {
        if (cancelled) return;
        const expired =
          cause instanceof ApiError && cause.code === "UNAUTHORIZED";
        setLoad({
          status: "error",
          expired,
          message:
            cause instanceof ApiError
              ? cause.message
              : "Keranjang tidak dapat dimuat.",
        });
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [locationToken, participantToken, refreshRelated]);

  /** Applies a mutation and adopts the server's cart as the source of truth. */
  const mutate = useCallback(
    async (key: string, op: () => Promise<Cart>): Promise<boolean> => {
      setBusy(key);
      try {
        const cart = await op();
        setLoad({ status: "ready", cart });
        void refreshRelated();
        return true;
      } catch (cause) {
        toast.error(
          cause instanceof ApiError
            ? cause.message
            : "Perubahan tidak dapat disimpan.",
        );
        return false;
      } finally {
        setBusy(null);
      }
    },
    [refreshRelated, toast],
  );

  /**
   * Moves the customer to the Payment step. No order, sub-order or payment is
   * created here — the order is created only when the customer confirms the
   * final action on the Payment page. The persisted cart is the server's source
   * of truth, so an order note the customer edited but did not save is flushed
   * to the cart first; this keeps the note intact across the Cart↔Payment
   * navigation. A failure keeps the note in the field and surfaces the error.
   */
  const handleProceed = useCallback(async () => {
    setSubmitting(true);
    try {
      if (
        load.status === "ready" &&
        orderNoteDraft !== (load.cart.orderNote ?? "")
      ) {
        await setGuestCartOrderNote(
          locationToken,
          participantToken,
          orderNoteDraft,
        );
      }
      // A push (not a replace) keeps the Cart in history, so the Payment page's
      // back navigation and the browser's back button both return here.
      router.push(`/qr/${encodeURIComponent(locationToken)}/payment`);
    } catch (cause) {
      if (cause instanceof ApiError && cause.code === "UNAUTHORIZED") {
        setLoad({ status: "error", expired: true, message: cause.message });
      } else {
        toast.error(
          cause instanceof ApiError
            ? cause.message
            : "Tidak dapat membuka halaman pembayaran.",
        );
      }
    } finally {
      // This route stays mounted between navigations (cacheComponents keeps its
      // state), so a `true` left behind would disable the button the next time
      // the cart is shown. Always settle.
      setSubmitting(false);
    }
  }, [load, locationToken, orderNoteDraft, participantToken, router, toast]);

  const cart = load.status === "ready" ? load.cart : null;
  const empty = cart !== null && cart.groups.length === 0;
  const hasUnavailable =
    cart?.groups.some((group) =>
      group.items.some((item) => !item.isAvailable),
    ) ?? false;

  return (
    <GuestShell
      nav={
        <GuestNavBar
          backHref={menuHref}
          title="Keranjang"
          trailing={
            <span className="text-body-sm text-muted-foreground tabular-nums">
              {cart ? `${cart.itemCount} item` : "Memuat…"}
            </span>
          }
        />
      }
      footer={
        cart && !empty ? (
          <div className="fixed inset-x-0 bottom-0 z-30 mx-auto max-w-md border-t border-border/30 bg-card/90 px-page-margin py-gutter-md backdrop-blur-md">
            <Button
              type="button"
              size="lg"
              className="h-11 w-full rounded-full text-label-lg"
              disabled={submitting || hasUnavailable}
              onClick={() => void handleProceed()}
            >
              {submitting ? (
                <LoaderCircle className="animate-spin" aria-hidden />
              ) : null}
              {submitting ? "Membuka pembayaran…" : "Lanjut ke Pembayaran"}
            </Button>
          </div>
        ) : null
      }
    >
      <section
        aria-label="Ringkasan Keranjang"
        className="flex flex-col gap-gutter-sm"
      >
        <h1 className="text-display-lg-mobile text-balance text-foreground">
          Keranjang
        </h1>
        <div className="flex items-center">
          <span className="inline-flex items-center gap-gutter-xs rounded-full bg-card px-gutter-md py-gutter-xs text-label-sm text-muted-foreground shadow-sm">
            <MapPin className="size-3.5 shrink-0 text-primary" aria-hidden />
            <span>{locationLabel}</span>
          </span>
        </div>
      </section>

      {load.status === "loading" ? (
        <div className="flex flex-col gap-section">
          <Skeleton className="h-24 w-full rounded-md" />
          <Skeleton className="h-24 w-full rounded-md" />
        </div>
      ) : null}

      {load.status === "error" ? (
        <Alert variant="destructive">
          <AlertTitle>
            {load.expired ? "Sesi telah berakhir" : "Gagal memuat keranjang"}
          </AlertTitle>
          <AlertDescription className="flex flex-col items-start gap-3">
            <span>
              {load.expired
                ? "Sesi lokasi ini sudah berakhir. Buka ulang menu dari kode QR untuk memulai sesi baru."
                : load.message}
            </span>
            <Link
              href={menuHref}
              className={cn(buttonVariants({ variant: "outline", size: "sm" }))}
            >
              <ChevronLeft aria-hidden />
              Kembali ke menu
            </Link>
          </AlertDescription>
        </Alert>
      ) : null}

      {cart ? (
        <>
          {related.length > 0 ? (
            <RelatedMenu
              items={related}
              busy={busy}
              onAdd={(item) => {
                if (item.hasOptions) {
                  setAdding(item);
                  return;
                }
                void mutate(`add:${item.id}`, () =>
                  addGuestCartItem(locationToken, participantToken, {
                    menuItemId: item.id,
                    quantity: 1,
                  }),
                );
              }}
            />
          ) : null}

          {empty ? (
            <p className="rounded-md bg-card p-gutter-lg text-center text-body-md text-muted-foreground">
              Keranjang masih kosong. Tambahkan item dari menu.
            </p>
          ) : (
            <div className="flex flex-col gap-section">
              {cart.groups.map((group) => (
                <section
                  key={group.outletId}
                  aria-label={group.outletName}
                  className="flex flex-col gap-gutter-sm"
                >
                  <div className="flex items-center justify-between gap-gutter-sm px-gutter-xs">
                    <div className="flex min-w-0 items-center gap-gutter-sm">
                      {restaurantLogos?.[group.outletId] ? (
                        <span className="flex size-5 shrink-0 overflow-hidden rounded-full bg-muted">
                          {/* eslint-disable-next-line @next/next/no-img-element */}
                          <img
                            src={restaurantLogos[group.outletId]}
                            alt=""
                            className="size-full object-cover"
                          />
                        </span>
                      ) : (
                        <Store
                          className="size-5 shrink-0 text-primary"
                          aria-hidden
                        />
                      )}
                      <h2 className="truncate text-label-md tracking-wide text-muted-foreground uppercase">
                        {group.outletName}
                      </h2>
                    </div>
                    <span className="shrink-0 text-label-md text-foreground tabular-nums">
                      {formatCurrency(group.subtotalAmount)}
                    </span>
                  </div>

                  <ul className="divide-y divide-border/40 overflow-hidden rounded-md bg-card">
                    {group.items.map((line) => (
                      <CartItemRow
                        key={line.id}
                        line={line}
                        busy={busy}
                        onChangeQuantity={(quantity) =>
                          void mutate(`qty:${line.id}`, () =>
                            updateGuestCartItem(
                              locationToken,
                              participantToken,
                              line.id,
                              { quantity },
                            ),
                          )
                        }
                        onRemove={() =>
                          void mutate(`remove:${line.id}`, () =>
                            removeGuestCartItem(
                              locationToken,
                              participantToken,
                              line.id,
                            ),
                          )
                        }
                        onEditOptions={() => {
                          setEditingOptions(line);
                        }}
                        onEditNote={() => {
                          setEditingNote(line);
                        }}
                      />
                    ))}
                  </ul>
                </section>
              ))}
            </div>
          )}

          {!empty ? (
            <section
              aria-labelledby="order-note-heading"
              className="flex flex-col gap-gutter-sm"
            >
              <div className="flex items-center justify-between px-gutter-xs">
                <label
                  htmlFor="order-note"
                  id="order-note-heading"
                  className="text-label-md tracking-wide text-muted-foreground uppercase"
                >
                  Catatan untuk pesanan
                </label>
                <span className="text-label-sm text-muted-foreground tabular-nums">
                  {orderNoteDraft.length}/{MAX_ORDER_NOTE_LENGTH}
                </span>
              </div>
              <div className="overflow-hidden rounded-md bg-card">
                <textarea
                  id="order-note"
                  aria-label="Catatan untuk pesanan"
                  value={orderNoteDraft}
                  rows={3}
                  maxLength={MAX_ORDER_NOTE_LENGTH}
                  onChange={(event) => setOrderNoteDraft(event.target.value)}
                  placeholder="Contoh: Pesanan dibungkus terpisah, tidak perlu sedotan."
                  className="w-full resize-none border-0 bg-transparent p-gutter-lg text-body-md text-foreground outline-none placeholder:text-muted-foreground focus:ring-0"
                />
              </div>
            </section>
          ) : null}

          {!empty ? (
            <>
              {hasUnavailable ? (
                <p className="rounded-md bg-destructive/10 p-gutter-md text-body-sm text-destructive">
                  Beberapa item tidak lagi tersedia. Hapus atau ubah item
                  tersebut untuk melanjutkan.
                </p>
              ) : null}

              <section aria-label="Ringkasan Pembayaran">
                <ul className="divide-y divide-border/40 overflow-hidden rounded-md bg-card">
                  <li className="flex items-center justify-between px-gutter-lg py-gutter-md">
                    <span className="text-body-md text-muted-foreground">
                      Subtotal
                    </span>
                    <span className="text-body-md text-foreground tabular-nums">
                      {formatCurrency(cart.subtotalAmount)}
                    </span>
                  </li>
                  <li className="flex items-center justify-between px-gutter-lg py-gutter-md">
                    <span className="text-headline-md text-foreground">
                      Total
                    </span>
                    <span className="text-headline-md text-foreground tabular-nums">
                      {formatCurrency(cart.totalAmount)}
                    </span>
                  </li>
                </ul>
              </section>
            </>
          ) : null}
        </>
      ) : null}

      {adding ? (
        <ProductConfigSheet
          key={`add-${adding.id}`}
          locationToken={locationToken}
          item={adding}
          submitting={busy === `options:${adding.id}`}
          onSubmit={(optionIds, quantity) =>
            void mutate(`options:${adding.id}`, () =>
              addGuestCartItem(locationToken, participantToken, {
                menuItemId: adding.id,
                quantity,
                optionIds,
              }),
            ).then((ok) => {
              if (ok) setAdding(null);
            })
          }
          onClose={() => setAdding(null)}
        />
      ) : null}

      {editingOptions ? (
        <ProductConfigSheet
          key={`edit-${editingOptions.id}`}
          locationToken={locationToken}
          item={lineAsMenuItem(editingOptions)}
          initialOptionIds={editingOptions.options.map(
            (option) => option.optionId,
          )}
          withQuantity={false}
          submitLabel="Simpan perubahan"
          submitting={busy === `options:${editingOptions.id}`}
          onSubmit={(optionIds) =>
            void mutate(`options:${editingOptions.id}`, () =>
              updateGuestCartItem(
                locationToken,
                participantToken,
                editingOptions.id,
                { optionIds },
              ),
            ).then((ok) => {
              if (ok) setEditingOptions(null);
            })
          }
          onClose={() => setEditingOptions(null)}
        />
      ) : null}

      {editingNote ? (
        <CartNoteSheet
          key={`note-${editingNote.id}`}
          line={editingNote}
          submitting={busy === `note:${editingNote.id}`}
          onSubmit={(note) =>
            void mutate(`note:${editingNote.id}`, () =>
              updateGuestCartItem(
                locationToken,
                participantToken,
                editingNote.id,
                { note },
              ),
            ).then((ok) => {
              if (ok) setEditingNote(null);
            })
          }
          onClose={() => setEditingNote(null)}
        />
      ) : null}
    </GuestShell>
  );
}

/**
 * One cart line: identity, chosen options, the line total, the item note
 * affordance, its quantity stepper, an options edit action, and remove. A line
 * whose item or restaurant assignment is no longer orderable is flagged and
 * frozen rather than dropped.
 */
function CartItemRow({
  line,
  busy,
  onChangeQuantity,
  onRemove,
  onEditOptions,
  onEditNote,
}: {
  line: CartLine;
  busy: string | null;
  onChangeQuantity: (quantity: number) => void;
  onRemove: () => void;
  onEditOptions: () => void;
  onEditNote: () => void;
}) {
  const quantityBusy = busy === `qty:${line.id}`;
  const removeBusy = busy === `remove:${line.id}`;
  const rowBusy = quantityBusy || removeBusy;

  return (
    <li
      className={cn(
        "flex items-start gap-gutter-md p-gutter-lg",
        !line.isAvailable && "opacity-70",
      )}
    >
      <div className="flex size-20 shrink-0 items-center justify-center overflow-hidden rounded bg-muted">
        {line.imageUrl ? (
          // eslint-disable-next-line @next/next/no-img-element
          <img src={line.imageUrl} alt="" className="size-full object-cover" />
        ) : (
          <UtensilsCrossed
            className="size-5 text-muted-foreground"
            aria-hidden
          />
        )}
      </div>

      <div className="flex min-w-0 flex-1 flex-col gap-gutter-sm">
        <div className="flex items-start justify-between gap-gutter-sm">
          <h3 className="min-w-0 text-headline-md text-foreground">
            {line.itemName}
          </h3>
          <span className="shrink-0 text-label-md text-foreground tabular-nums">
            {formatCurrency(line.lineTotalAmount)}
          </span>
        </div>

        {!line.isAvailable ? (
          <Badge variant="destructive" className="w-fit">
            Tidak tersedia
          </Badge>
        ) : null}

        {line.options.length > 0 ? (
          <p className="text-body-sm text-muted-foreground">
            {line.options.map((option) => option.optionName).join(" · ")}
          </p>
        ) : null}

        <LineNote line={line} onEdit={onEditNote} />

        <div className="flex items-center justify-between gap-gutter-sm pt-gutter-xs">
          <QuantityStepper
            value={line.quantity}
            onChange={onChangeQuantity}
            label={line.itemName}
            disabled={rowBusy || !line.isAvailable}
          />
          <div className="flex items-center gap-gutter-xs">
            {line.hasOptions ? (
              <button
                type="button"
                aria-label={`Ubah opsi ${line.itemName}`}
                disabled={rowBusy}
                onClick={onEditOptions}
                className="inline-flex size-8 items-center justify-center rounded-full text-muted-foreground transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:opacity-40"
              >
                <SlidersHorizontal className="size-4.5" aria-hidden />
              </button>
            ) : null}
            <button
              type="button"
              aria-label={`Hapus ${line.itemName}`}
              disabled={rowBusy}
              onClick={onRemove}
              className="inline-flex size-8 items-center justify-center rounded-full text-muted-foreground transition-opacity ease-state-change outline-none hover:text-destructive focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:opacity-40"
            >
              {removeBusy ? (
                <LoaderCircle className="size-4.5 animate-spin" aria-hidden />
              ) : (
                <Trash2 className="size-4.5" aria-hidden />
              )}
            </button>
          </div>
        </div>
      </div>
    </li>
  );
}

/**
 * Per-item note: an inline, primary-tinted action that opens the lightweight
 * note sheet — showing the note's text once it exists, or the "Tambah catatan"
 * affordance when it does not, so notes never expand the row.
 */
function LineNote({ line, onEdit }: { line: CartLine; onEdit: () => void }) {
  return (
    <button
      type="button"
      aria-label={
        line.note
          ? `Ubah catatan untuk ${line.itemName}`
          : `Tambah catatan untuk ${line.itemName}`
      }
      onClick={onEdit}
      className="inline-flex w-fit max-w-full items-center gap-gutter-xs self-start rounded-sm text-body-sm text-primary transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
    >
      <SquarePen className="size-4 shrink-0" aria-hidden />
      <span className="min-w-0 truncate">
        {line.note ? line.note : "Tambah catatan"}
      </span>
    </button>
  );
}

/**
 * "Mungkin Kamu Juga Suka": one horizontal row of wide cards drawn from every
 * restaurant at the location, excluding items already in the cart (UNIFIED §9).
 * Each card names its restaurant; option items open the configuration sheet.
 */
function RelatedMenu({
  items,
  busy,
  onAdd,
}: {
  items: CartRelatedItem[];
  busy: string | null;
  onAdd: (item: PublicMenuItem) => void;
}) {
  const pendingId = busy?.startsWith("add:") ? busy.slice("add:".length) : null;

  return (
    <section className="flex flex-col gap-gutter-md">
      <h2 className="text-headline-md text-foreground">
        Mungkin Kamu Juga Suka
      </h2>
      <RecommendationRow
        items={items}
        onSelect={onAdd}
        pendingId={pendingId}
        showOutlet
      />
    </section>
  );
}
