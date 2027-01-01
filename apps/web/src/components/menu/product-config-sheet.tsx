"use client";

import { useEffect, useRef, useState } from "react";
import {
  Check,
  CircleAlert,
  LoaderCircle,
  UtensilsCrossed,
  X,
} from "lucide-react";

import { QuantityStepper } from "@/components/menu/quantity-stepper";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { ApiError } from "@/lib/api/client";
import { fetchPublicItemOptions } from "@/lib/api/public";
import type { MenuItemOptionGroup, PublicMenuItem } from "@/lib/api/types";
import { formatCurrency } from "@/lib/format";
import {
  activeGroups,
  countIn,
  defaultSelection,
  selectionDelta,
} from "@/lib/menu-options";
import { cn } from "@/lib/utils";

/**
 * Guest configuration bottom sheet (Phase 3B, ADR-020). Shown for a menu item
 * whose `hasOptions` is true: it loads the item's variant and modifier groups
 * from the location-scoped public endpoint, lets the guest choose within each
 * group's rules, and previews the resulting unit price.
 *
 * The displayed price uses the same formula the server enforces
 * (`base + Σ variant deltas + Σ modifier deltas`); the authoritative price is
 * recomputed server-side when the line is added or edited (Phase 5B), so the
 * client only ever sends the chosen option ids. The same sheet serves both
 * flows: adding a new line (quantity + "Tambah ke keranjang") and editing an
 * existing line's options (option ids only, quantity hidden).
 */

type LoadState =
  | { status: "loading" }
  | { status: "error"; message: string }
  | { status: "ready"; groups: MenuItemOptionGroup[] };

/**
 * The starting selection: the caller's existing option ids (editing a line),
 * kept only where they still exist as active choices, or the default selection
 * when adding. A stale id for a now-inactive option is dropped, which surfaces
 * as an unmet required group rather than a silent invalid selection.
 */
function initialSelection(
  groups: MenuItemOptionGroup[],
  optionIds: string[] | undefined,
): string[] {
  if (!optionIds || optionIds.length === 0) return defaultSelection(groups);
  const available = new Set(
    groups.flatMap((group) => group.options.map((option) => option.id)),
  );
  return optionIds.filter((id) => available.has(id));
}

type Props = {
  locationToken: string;
  item: PublicMenuItem;
  /** Option ids already chosen (editing a cart line); omitted when adding. */
  initialOptionIds?: string[];
  /** Shows the quantity stepper; hidden for option-only edits of a line. */
  withQuantity?: boolean;
  /** Primary action label, e.g. "Tambah ke keranjang" or "Simpan perubahan". */
  submitLabel?: string;
  submitting?: boolean;
  onSubmit: (optionIds: string[], quantity: number) => void;
  onClose: () => void;
};

export function ProductConfigSheet({
  locationToken,
  item,
  initialOptionIds,
  withQuantity = true,
  submitLabel = "Tambah ke keranjang",
  submitting = false,
  onSubmit,
  onClose,
}: Props) {
  const [state, setState] = useState<LoadState>({ status: "loading" });
  const [selected, setSelected] = useState<string[]>([]);
  const [quantity, setQuantity] = useState(1);
  // Frozen at mount: callers remount the sheet (keyed) per item/line, so the
  // initial selection never changes underneath the effect below.
  const initialRef = useRef(initialOptionIds);

  useEffect(() => {
    let cancelled = false;

    void (async () => {
      try {
        const options = await fetchPublicItemOptions(locationToken, item.id);
        if (cancelled) return;
        const groups = activeGroups(options);
        setState({ status: "ready", groups });
        setSelected(initialSelection(groups, initialRef.current));
      } catch (cause) {
        if (cancelled) return;
        setState({
          status: "error",
          message:
            cause instanceof ApiError
              ? cause.message
              : "Opsi tidak dapat dimuat.",
        });
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [locationToken, item.id]);

  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape") onClose();
    }
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [onClose]);

  function toggle(group: MenuItemOptionGroup, optionId: string) {
    setSelected((current) => {
      if (group.selectionType === "SINGLE") {
        return [
          ...current.filter(
            (id) => !group.options.some((option) => option.id === id),
          ),
          optionId,
        ];
      }
      if (current.includes(optionId)) {
        return current.filter((id) => id !== optionId);
      }
      if (countIn(group, current) >= group.maxSelect) return current;
      return [...current, optionId];
    });
  }

  const groups = state.status === "ready" ? state.groups : [];
  const unmet = groups.filter(
    (group) =>
      group.isRequired &&
      countIn(group, selected) < Math.max(1, group.minSelect),
  );
  const delta = selectionDelta(groups, selected);

  return (
    <div className="fixed inset-0 z-50 mx-auto flex max-w-md flex-col justify-end">
      <button
        type="button"
        aria-label="Tutup panel produk"
        className="absolute inset-0 bg-foreground/40 backdrop-blur-xs"
        onClick={onClose}
      />

      <div
        role="dialog"
        aria-modal="true"
        aria-label={item.name}
        className="relative flex max-h-[85svh] w-full flex-col overflow-hidden rounded-t-xl bg-background shadow-xl"
      >
        <div className="flex flex-col gap-gutter-sm px-page-margin pt-gutter-sm">
          <span
            className="mx-auto h-1 w-9 rounded-full bg-border"
            aria-hidden
          />

          <div className="flex items-start gap-gutter-md">
            <div className="flex size-12 shrink-0 items-center justify-center overflow-hidden rounded bg-muted">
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
            <div className="flex min-w-0 flex-1 flex-col gap-gutter-xs">
              <h2 className="truncate text-headline-md text-foreground">
                {item.name}
              </h2>
              <span className="text-body-sm text-muted-foreground tabular-nums">
                Harga dasar {formatCurrency(item.priceAmount)}
              </span>
            </div>
            <button
              type="button"
              aria-label="Tutup"
              onClick={onClose}
              className="inline-flex size-8 shrink-0 items-center justify-center rounded-full bg-muted text-muted-foreground transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
            >
              <X className="size-4.5" aria-hidden />
            </button>
          </div>
        </div>

        <div className="flex min-h-0 flex-1 flex-col gap-gutter-lg overflow-y-auto px-page-margin pt-gutter-lg">
          {state.status === "loading" ? (
            <div className="flex flex-col gap-gutter-md">
              <Skeleton className="h-4 w-24 rounded-md" />
              <Skeleton className="h-24 w-full rounded-md" />
              <Skeleton className="h-24 w-full rounded-md" />
            </div>
          ) : null}

          {state.status === "error" ? (
            <Alert variant="destructive">
              <AlertTitle>Gagal memuat opsi</AlertTitle>
              <AlertDescription>{state.message}</AlertDescription>
            </Alert>
          ) : null}

          {groups.map((group) => {
            const multiple = group.selectionType === "MULTIPLE";
            return (
              <div key={group.id} className="flex flex-col gap-gutter-sm">
                <h3 className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase">
                  {group.name}
                </h3>

                <div
                  role={multiple ? "group" : "radiogroup"}
                  aria-label={group.name}
                  className="divide-y divide-border/40 overflow-hidden rounded-md bg-card"
                >
                  {group.options.map((option) => (
                    <ChoiceRow
                      key={option.id}
                      label={option.name}
                      delta={option.priceDeltaAmount}
                      multiple={multiple}
                      selected={selected.includes(option.id)}
                      onSelect={() => toggle(group, option.id)}
                    />
                  ))}
                </div>
              </div>
            );
          })}
        </div>

        <div className="flex flex-col gap-gutter-md px-page-margin pt-gutter-md pb-gutter-xl">
          {unmet.length > 0 ? (
            <p className="flex items-start gap-gutter-xs text-label-sm text-destructive">
              <CircleAlert className="mt-0.5 size-3.5 shrink-0" aria-hidden />
              Pilih opsi wajib terlebih dahulu:{" "}
              {unmet.map((group) => group.name).join(", ")}.
            </p>
          ) : null}

          <dl className="flex flex-col gap-gutter-xs text-body-md">
            <div className="flex items-center justify-between text-muted-foreground">
              <dt>Harga dasar</dt>
              <dd className="tabular-nums">
                {formatCurrency(item.priceAmount)}
              </dd>
            </div>
            {delta > 0 ? (
              <div className="flex items-center justify-between text-muted-foreground">
                <dt>Tambahan opsi</dt>
                <dd className="tabular-nums">+{formatCurrency(delta)}</dd>
              </div>
            ) : null}
            <div className="flex items-center justify-between font-medium text-foreground">
              <dt>Harga satuan</dt>
              <dd className="tabular-nums">
                {formatCurrency(item.priceAmount + delta)}
              </dd>
            </div>
          </dl>

          <div className="flex items-center gap-gutter-md">
            {withQuantity ? (
              <QuantityStepper
                value={quantity}
                onChange={setQuantity}
                label="jumlah"
                disabled={submitting}
              />
            ) : null}
            <Button
              type="button"
              size="lg"
              className="h-11 flex-1 rounded-full px-gutter-lg text-label-lg"
              disabled={unmet.length > 0 || submitting}
              onClick={() => onSubmit(selected, quantity)}
            >
              {submitting ? (
                <LoaderCircle className="animate-spin" aria-hidden />
              ) : null}
              {submitLabel}
              <span className="text-label-sm tabular-nums opacity-80">
                {formatCurrency((item.priceAmount + delta) * quantity)}
              </span>
            </Button>
          </div>
        </div>
      </div>
    </div>
  );
}

/**
 * One choice inside a group's inset grouped list: a flat row that keeps only the
 * hairline divider from its container — the row itself draws no stroke, tint or
 * pill, so a group reads as one iOS list rather than a stack of chips.
 */
function ChoiceRow({
  label,
  delta,
  selected,
  multiple,
  onSelect,
}: {
  label: string;
  delta: number;
  selected: boolean;
  multiple: boolean;
  onSelect: () => void;
}) {
  return (
    <button
      type="button"
      role={multiple ? "checkbox" : "radio"}
      aria-checked={selected}
      onClick={onSelect}
      className="flex w-full items-center gap-gutter-md px-gutter-lg py-gutter-md text-left transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
    >
      <span
        aria-hidden
        className={cn(
          "flex size-5 shrink-0 items-center justify-center transition-colors",
          multiple ? "rounded-[6px]" : "rounded-full",
          selected ? "bg-primary" : "border-[1.5px] border-input",
        )}
      >
        {selected ? (
          multiple ? (
            <Check className="size-3.5 text-primary-foreground" aria-hidden />
          ) : (
            <span className="size-2 rounded-full bg-primary-foreground" />
          )
        ) : null}
      </span>

      <span className="min-w-0 flex-1 text-body-lg">{label}</span>

      {delta > 0 ? (
        <span className="shrink-0 text-body-lg text-muted-foreground tabular-nums">
          +{formatCurrency(delta)}
        </span>
      ) : null}
    </button>
  );
}
