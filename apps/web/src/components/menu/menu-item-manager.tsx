"use client";

import { useEffect, useMemo, useState } from "react";
import {
  LoaderCircle,
  Pencil,
  Save,
  Search,
  SlidersHorizontal,
  UtensilsCrossed,
  X,
} from "lucide-react";

import { Pill } from "@/components/dashboard/pill";
import {
  MenuItemForm,
  type MenuItemFormValues,
} from "@/components/menu/menu-item-form";
import { MenuItemOptionsEditor } from "@/components/menu/menu-item-options-editor";
import { Modal } from "@/components/platform/modal";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip } from "@/components/ui/tooltip";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import {
  createMenuItem,
  searchMenuItems,
  setMenuItemAvailability,
  updateMenuItem,
} from "@/lib/api/merchant";
import type { Category, MenuItem } from "@/lib/api/types";
import { formatCurrency } from "@/lib/format";
import { cn } from "@/lib/utils";

type Props = {
  outletId: string;
  categories: Category[];
  items: MenuItem[];
  canManage: boolean;
  /** `"all"` or a category id, selected on the category strip. */
  categoryId: string;
  onCategoryChange: (id: string) => void;
  /** Held by the page: the header's "Item baru" opens this same sheet. */
  creating: boolean;
  onCreatingChange: (open: boolean) => void;
  onChanged: () => void;
  onItemUpdated: (item: MenuItem) => void;
};

type StockFilter = "all" | "available" | "soldout";

function messageOf(cause: unknown, fallback: string): string {
  return cause instanceof ApiError ? cause.message : fallback;
}

/** iOS pill actions (UI-UX.md §3): quiet neutral, tonal, and filled primary. */
const PILL_BASE =
  "inline-flex items-center justify-center gap-gutter-xs transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:pointer-events-none disabled:opacity-50";
const QUIET_PILL = cn(
  PILL_BASE,
  "min-h-9 rounded-full bg-background px-gutter-md text-label-sm text-foreground hover:bg-muted",
);
const TONAL_PILL = cn(
  PILL_BASE,
  "min-h-9 rounded-full bg-secondary px-gutter-md text-label-sm text-primary hover:bg-secondary/80",
);
const ICON_BUTTON_CLASS =
  "size-9 shrink-0 rounded-full bg-background text-muted-foreground hover:bg-muted";

/** Stock tabs: tonal when picked, a raised inset card when not. */
const STOCK_TAB = cn(
  PILL_BASE,
  "min-h-9 shrink-0 rounded-full px-gutter-md text-label-sm",
);
const STOCK_TABS: { id: StockFilter; label: string }[] = [
  { id: "all", label: "Semua" },
  { id: "available", label: "Tersedia" },
  { id: "soldout", label: "Habis" },
];

/** Modal footer actions (UI-UX.md §8): quiet cancel pill + filled primary. */
const FOOTER_CANCEL =
  "min-h-10 rounded-full bg-card px-gutter-lg text-label-md text-foreground shadow-sm hover:bg-muted";
const FOOTER_SUBMIT = "min-h-10 rounded-full px-gutter-lg text-label-md";
const CREATE_FORM_ID = "menu-item-create";
const EDIT_FORM_ID = "menu-item-edit";

/**
 * Search bounds, matching the till's (ADR-049): the request is debounced so a
 * search costs one call per pause, only runs once the query is worth sending,
 * and is capped to the server's page size.
 */
const SEARCH_DEBOUNCE_MS = 250;
const SEARCH_MIN_RUNES = 2;
const SEARCH_RESULT_LIMIT = 50;

/**
 * Toolbar and card grid for one outlet's catalog. Every item is a card with its
 * own availability toggle; the sheet that edits it stays the same one the
 * dashboard has always used.
 */
export function MenuItemManager({
  outletId,
  categories,
  items,
  canManage,
  categoryId,
  onCategoryChange,
  creating,
  onCreatingChange,
  onChanged,
  onItemUpdated,
}: Props) {
  const [query, setQuery] = useState("");
  /** The debounced query the grid is actually showing results for. */
  const [search, setSearch] = useState("");
  const [searchResults, setSearchResults] = useState<{
    outletId: string;
    items: MenuItem[];
  } | null>(null);
  const [stockFilter, setStockFilter] = useState<StockFilter>("all");
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editingOptionsId, setEditingOptionsId] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const toast = useToast();

  const categoryById = useMemo(
    () => new Map(categories.map((category) => [category.id, category])),
    [categories],
  );

  // Typing is debounced so a search costs one request per pause, not one per
  // keystroke.
  useEffect(() => {
    const timer = setTimeout(() => setSearch(query.trim()), SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [query]);

  // Names are matched server-side, so a spelling the merchant half-remembers
  // ("nasgor", "ayam bakr") still finds the item — the same typo-tolerant
  // endpoint the till searches (ADR-049). A superseded request is discarded, so
  // the answer to the last keystroke always wins over an earlier, slower one.
  useEffect(() => {
    if (!outletId || search.length < SEARCH_MIN_RUNES) return;

    let cancelled = false;
    void (async () => {
      try {
        const found = await searchMenuItems(outletId, {
          query: search,
          categoryId: categoryId === "all" ? undefined : categoryId,
          limit: SEARCH_RESULT_LIMIT,
        });
        if (cancelled) return;
        setSearchResults({ outletId, items: found });
      } catch (cause) {
        if (cancelled) return;
        setSearchResults({ outletId, items: [] });
        toast.error(messageOf(cause, "Pencarian menu tidak dapat dimuat."));
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [outletId, search, categoryId, toast]);

  const searching = search.length >= SEARCH_MIN_RUNES;
  // Tagged with the outlet it was fetched for, so another outlet's hits can
  // never flash here while its own request is in flight.
  const matches =
    searchResults?.outletId === outletId ? searchResults.items : null;
  const gridLoading = searching && matches === null;

  const visibleItems = useMemo(() => {
    // A search reads the server's typo-tolerant hits; browsing reads the outlet
    // catalog the page already loaded. The server arm only sees *active* items,
    // so anything typed exactly is merged back in from the loaded catalog —
    // otherwise a deactivated item could never be found here and switched on
    // again. Either way the category strip and the stock tab narrow the result.
    let pool = items;
    if (searching) {
      const byId = new Map((matches ?? []).map((item) => [item.id, item]));
      const needle = search.toLowerCase();
      for (const item of items) {
        if (!byId.has(item.id) && item.name.toLowerCase().includes(needle)) {
          byId.set(item.id, item);
        }
      }
      pool = [...byId.values()];
    }

    return pool.filter(
      (item) =>
        (categoryId === "all" || item.categoryId === categoryId) &&
        (stockFilter === "all" ||
          (stockFilter === "available" ? item.isAvailable : !item.isAvailable)),
    );
  }, [items, matches, searching, search, categoryId, stockFilter]);

  const editingItem = editingId
    ? (items.find((item) => item.id === editingId) ?? null)
    : null;
  const optionsItem = editingOptionsId
    ? (items.find((item) => item.id === editingOptionsId) ?? null)
    : null;

  const activeCategory = categoryById.get(categoryId);

  async function handleCreate(values: MenuItemFormValues) {
    setSaving(true);
    try {
      await createMenuItem(outletId, values);
      onCreatingChange(false);
      onChanged();
    } finally {
      setSaving(false);
    }
  }

  async function handleUpdate(item: MenuItem, values: MenuItemFormValues) {
    setSaving(true);
    try {
      await updateMenuItem(item.id, values);
      setEditingId(null);
      onChanged();
    } finally {
      setSaving(false);
    }
  }

  async function toggleAvailability(item: MenuItem) {
    setBusyId(item.id);
    try {
      const updated = await setMenuItemAvailability(item.id, !item.isAvailable);
      onItemUpdated(updated);
    } catch (cause) {
      toast.error(messageOf(cause, "Gagal mengubah ketersediaan."));
    } finally {
      setBusyId(null);
    }
  }

  return (
    <>
      <section
        aria-label="Filter dan Pencarian Item Menu"
        className="sticky top-[61px] z-20 -mx-page-margin flex flex-col justify-between gap-gutter-md bg-background px-page-margin py-3 md:flex-row md:items-center lg:static lg:mx-0 lg:bg-transparent lg:px-0 lg:py-0"
      >
        <div className="flex flex-wrap items-center gap-gutter-sm">
          <h2 className="text-headline-md text-foreground">Item menu</h2>
          <span className="rounded-full bg-secondary px-gutter-sm py-0.5 text-label-sm text-primary tabular-nums">
            {activeCategory ? activeCategory.name : "Semua kategori"} ·{" "}
            {visibleItems.length} item
          </span>
          {categoryId === "all" ? null : (
            <button
              type="button"
              onClick={() => onCategoryChange("all")}
              className="inline-flex min-h-7 items-center gap-1 rounded-full bg-card px-gutter-sm text-label-sm text-muted-foreground shadow-sm transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
            >
              <X className="size-3.5" aria-hidden />
              Reset
            </button>
          )}
        </div>

        <div className="flex flex-col gap-gutter-sm sm:flex-row sm:items-center">
          <div className="relative sm:w-64 sm:shrink-0">
            <Search
              className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
              aria-hidden
            />
            <Input
              type="search"
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              placeholder="Cari nama item..."
              aria-label="Cari nama item"
              className="min-h-10 rounded-full border-border/40 bg-card pr-3 pl-9 text-body-sm"
            />
          </div>

          <div className="flex shrink-0 items-center gap-gutter-xs">
            {STOCK_TABS.map((tab) => {
              const active = tab.id === stockFilter;
              return (
                <button
                  key={tab.id}
                  type="button"
                  aria-pressed={active}
                  onClick={() => setStockFilter(tab.id)}
                  className={cn(
                    STOCK_TAB,
                    active
                      ? "bg-secondary text-primary"
                      : "bg-card text-foreground shadow-sm hover:bg-muted/60",
                  )}
                >
                  {tab.label}
                </button>
              );
            })}
          </div>
        </div>
      </section>

      <section aria-label="Daftar Item Menu">
        {gridLoading ? (
          // The board holds its shape while the server answers, so a search
          // never flashes the empty state on its way in.
          <div className="columns-1 gap-gutter-md md:columns-2 xl:columns-3">
            {Array.from({ length: 3 }, (_, index) => (
              <Skeleton
                key={index}
                className="mb-gutter-md h-44 w-full break-inside-avoid rounded-xl"
              />
            ))}
          </div>
        ) : visibleItems.length === 0 ? (
          // Outside the board: a full-width message has no column to sit in.
          <p className="rounded-xl border border-border/20 bg-card p-gutter-xl text-center text-body-md text-muted-foreground">
            {searching
              ? "Tidak ada item yang cocok dengan pencarian."
              : items.length === 0
                ? "Belum ada item pada outlet ini."
                : "Tidak ada item menu di filter ini."}
          </p>
        ) : (
          /* Columns, not a row grid: cards differ in height by how much they
             carry, so a bento board keeps them packed instead of leaving the
             shorter card's space empty under each row. */
          <div className="columns-1 gap-gutter-md md:columns-2 xl:columns-3">
            {visibleItems.map((item) => (
              <article
                key={item.id}
                className="mb-gutter-md flex break-inside-avoid flex-col justify-between gap-gutter-md rounded-xl border border-border/20 bg-card p-gutter-md shadow-sm"
              >
                <div className="flex min-w-0 items-start gap-gutter-md">
                  <div
                    className={cn(
                      "flex size-16 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-background",
                      item.imageUrl
                        ? null
                        : "border border-border/30 text-muted-foreground",
                    )}
                  >
                    {item.imageUrl ? (
                      // The CDN host is unknown at build time, so a plain <img> is
                      // used instead of next/image with remote patterns.
                      // eslint-disable-next-line @next/next/no-img-element
                      <img
                        src={item.imageUrl}
                        alt=""
                        className="size-full object-cover"
                      />
                    ) : (
                      <UtensilsCrossed className="size-5" aria-hidden />
                    )}
                  </div>

                  <div className="flex min-w-0 flex-1 flex-col gap-1">
                    <div className="flex items-start justify-between gap-gutter-xs">
                      <h3 className="truncate text-title-md text-foreground">
                        {item.name}
                      </h3>
                      <Pill tone={item.isAvailable ? "tonal" : "error"}>
                        {item.isAvailable ? "Tersedia" : "Habis"}
                      </Pill>
                    </div>

                    <div className="flex min-w-0 items-center gap-gutter-xs">
                      <span className="truncate text-body-sm text-muted-foreground">
                        {categoryById.get(item.categoryId)?.name ??
                          "Tanpa kategori"}
                      </span>
                      {item.isActive ? null : (
                        <Pill tone="neutral">Nonaktif</Pill>
                      )}
                    </div>

                    <span className="pt-0.5 text-headline-md text-foreground tabular-nums">
                      {formatCurrency(item.priceAmount)}
                    </span>
                  </div>
                </div>

                {canManage ? (
                  <div className="flex items-center justify-between gap-gutter-xs border-t border-border/20 pt-gutter-sm">
                    <button
                      type="button"
                      disabled={busyId === item.id}
                      onClick={() => void toggleAvailability(item)}
                      className={cn(QUIET_PILL, "min-w-0 flex-1")}
                    >
                      {busyId === item.id ? (
                        <LoaderCircle
                          className="size-4 animate-spin"
                          aria-hidden
                        />
                      ) : null}
                      {item.isAvailable ? "Tandai habis" : "Aktifkan"}
                    </button>
                    <button
                      type="button"
                      disabled={busyId === item.id}
                      onClick={() => {
                        setEditingId(null);
                        setEditingOptionsId(item.id);
                      }}
                      className={TONAL_PILL}
                    >
                      <SlidersHorizontal className="size-4" aria-hidden />
                      Opsi
                    </button>
                    <Tooltip label={`Ubah ${item.name}`}>
                      <Button
                        type="button"
                        size="icon-sm"
                        variant="ghost"
                        aria-label={`Ubah ${item.name}`}
                        className={ICON_BUTTON_CLASS}
                        onClick={() => {
                          setEditingOptionsId(null);
                          setEditingId(item.id);
                        }}
                      >
                        <Pencil aria-hidden />
                      </Button>
                    </Tooltip>
                  </div>
                ) : null}
              </article>
            ))}
          </div>
        )}
      </section>

      <Modal
        open={creating}
        onClose={() => onCreatingChange(false)}
        title="Tambah item menu"
        footer={
          <>
            <Button
              type="button"
              variant="ghost"
              disabled={saving}
              onClick={() => onCreatingChange(false)}
              className={FOOTER_CANCEL}
            >
              Batal
            </Button>
            <Button
              type="submit"
              form={CREATE_FORM_ID}
              disabled={saving || categories.length === 0}
              className={FOOTER_SUBMIT}
            >
              {saving ? (
                <LoaderCircle className="animate-spin" aria-hidden />
              ) : (
                <Save aria-hidden />
              )}
              Tambah item
            </Button>
          </>
        }
      >
        <MenuItemForm
          formId={CREATE_FORM_ID}
          outletId={outletId}
          categories={categories}
          onSubmit={handleCreate}
          onCancel={() => onCreatingChange(false)}
        />
      </Modal>

      <Modal
        open={editingItem !== null}
        onClose={() => setEditingId(null)}
        title="Ubah item menu"
        footer={
          <>
            <Button
              type="button"
              variant="ghost"
              disabled={saving}
              onClick={() => setEditingId(null)}
              className={FOOTER_CANCEL}
            >
              Batal
            </Button>
            <Button
              type="submit"
              form={EDIT_FORM_ID}
              disabled={saving || categories.length === 0}
              className={FOOTER_SUBMIT}
            >
              {saving ? (
                <LoaderCircle className="animate-spin" aria-hidden />
              ) : (
                <Save aria-hidden />
              )}
              Simpan perubahan
            </Button>
          </>
        }
      >
        {editingItem ? (
          <MenuItemForm
            formId={EDIT_FORM_ID}
            outletId={outletId}
            categories={categories}
            initial={editingItem}
            onSubmit={(values) => handleUpdate(editingItem, values)}
            onCancel={() => setEditingId(null)}
          />
        ) : null}
      </Modal>

      {optionsItem ? (
        <MenuItemOptionsEditor
          itemId={optionsItem.id}
          description={`${optionsItem.name} · harga dasar ${formatCurrency(optionsItem.priceAmount)}`}
          onSaved={() => {
            setEditingOptionsId(null);
            onChanged();
          }}
          onCancel={() => setEditingOptionsId(null)}
        />
      ) : null}
    </>
  );
}
