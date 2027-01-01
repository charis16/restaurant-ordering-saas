"use client";

import { useEffect, useRef, useState } from "react";
import {
  BookOpen,
  Check,
  ChevronRight,
  History,
  Plus,
  Search,
  SearchX,
  SlidersHorizontal,
  Store,
  UtensilsCrossed,
  X,
} from "lucide-react";

import { ImageGallery } from "@/components/menu/image-gallery";
import {
  RecommendationRow,
  toMenuItem,
} from "@/components/menu/recommendation-row";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { searchLocationMenu } from "@/lib/api/public";
import type {
  CartRelatedItem,
  LocationMenu,
  PublicMenuCategory,
  PublicMenuRestaurant,
  PublicMenuItem,
} from "@/lib/api/types";
import { formatCurrency } from "@/lib/format";

/**
 * The unified customer menu (Phase 5A): every restaurant active at the location
 * is reachable through a compact restaurant switcher, and only the selected
 * restaurant's menu is rendered at a time — its categories in order, its own
 * sticky, scroll-aware category navigation, and its own recommendation row.
 *
 * Switching restaurants is pure presentation state: it never touches the dining
 * session, the participant identity, or the unified cart, so items added at one
 * restaurant stay in the cart while another is browsed (the cart is
 * server-persisted per participant + location — ADR-039).
 *
 * An item without options is added straight to the cart; an item with options
 * opens the configuration sheet. Both need the table's dining session, which is
 * opened automatically as soon as the QR resolves, so the actions stay disabled
 * until it is ready.
 */

/** State of the unified menu fetch, tracked per token+retry like the page's resolve. */
export type MenuState =
  | { status: "loading" }
  | { status: "error"; message: string }
  | { status: "ready"; menu: LocationMenu };

type Props = {
  state: MenuState;
  canOrder: boolean;
  /** Raw QR token; the server resolves the search scope from it (ADR-048). */
  locationToken: string;
  /** True while the next page of categories is being fetched. */
  loadingMore: boolean;
  /** Requests the next page of categories, called as the list nears its end. */
  onLoadMore: () => void;
  onAdd: (item: PublicMenuItem) => void;
  onConfigure: (item: PublicMenuItem) => void;
  /** Recommendations per outlet id, already split by restaurant (may be empty). */
  recommendations: Record<string, CartRelatedItem[]>;
};

export function GuestMenu({
  state,
  canOrder,
  locationToken,
  loadingMore,
  onLoadMore,
  onAdd,
  onConfigure,
  recommendations,
}: Props) {
  if (state.status === "loading") {
    return (
      <div className="flex flex-col gap-section">
        <Skeleton className="h-24 w-full rounded-md" />
        <Skeleton className="h-5 w-40 rounded-md" />
        <Skeleton className="h-56 w-full rounded-md" />
        <Skeleton className="h-40 w-full rounded-md" />
      </div>
    );
  }

  if (state.status === "error") {
    return (
      <Alert variant="destructive">
        <AlertTitle>Gagal memuat menu</AlertTitle>
        <AlertDescription>{state.message}</AlertDescription>
      </Alert>
    );
  }

  const { restaurants } = state.menu;
  if (restaurants.length === 0) {
    return (
      <p className="rounded-md bg-card p-gutter-lg text-body-md text-muted-foreground">
        Belum ada menu tersedia di lokasi ini.
      </p>
    );
  }

  return (
    <RestaurantMenu
      restaurants={restaurants}
      recommendations={recommendations}
      canOrder={canOrder}
      locationToken={locationToken}
      loadingMore={loadingMore}
      onLoadMore={onLoadMore}
      onAdd={onAdd}
      onConfigure={onConfigure}
    />
  );
}

/** Distance kept between the sticky bar and a section scrolled to. */
const SCROLL_GAP = 8;

/**
 * The pseudo-category the picker always offers. It is not a real category but
 * the top of the list, where every category is reachable by scrolling. Real
 * category ids are UUIDs, so this sentinel can never collide with one.
 */
const ALL_CATEGORY_ID = "__all__";
const ALL_CATEGORY_NAME = "Semua";

/**
 * Height of the sticky chrome an anchored section must clear: the translucent
 * nav bar plus the sticky menu search field pinned below it. The outlet and
 * category pickers are a static inset list, as in the design, so they add
 * nothing to it.
 */
function stickyChromeHeight(): number {
  const nav = document.querySelector<HTMLElement>("header");
  const search = document.querySelector<HTMLElement>("[data-menu-search]");
  return (
    (nav?.getBoundingClientRect().height ?? 0) +
    (search?.getBoundingClientRect().height ?? 0)
  );
}

/**
 * The selected restaurant: an inset grouped picker (outlet, category) at the
 * top, then that restaurant's recommendations and its categories. The picker and
 * the active-category tracking are scoped to the selection only, so navigating
 * here never mixes another restaurant's categories (the menus are unified, the
 * sessions are not).
 */
function RestaurantMenu({
  restaurants,
  recommendations,
  canOrder,
  locationToken,
  loadingMore,
  onLoadMore,
  onAdd,
  onConfigure,
}: {
  restaurants: PublicMenuRestaurant[];
  recommendations: Record<string, CartRelatedItem[]>;
  canOrder: boolean;
  locationToken: string;
  loadingMore: boolean;
  onLoadMore: () => void;
  onAdd: (item: PublicMenuItem) => void;
  onConfigure: (item: PublicMenuItem) => void;
}) {
  // Default selection: the first restaurant in the location's configured display
  // order (also the only one when a single restaurant is assigned).
  const [selectedId, setSelectedId] = useState(restaurants[0].outletId);
  const [switcherOpen, setSwitcherOpen] = useState(false);
  const selected =
    restaurants.find((restaurant) => restaurant.outletId === selectedId) ??
    restaurants[0];
  const { categories } = selected;

  const listRef = useRef<HTMLDivElement | null>(null);
  // The active category is tagged with its restaurant, so switching restaurants
  // falls back to the new restaurant's first category without an effect. It
  // starts at "Semua" because the guest opens the menu at the very top.
  const [active, setActive] = useState<{
    outletId: string;
    categoryId: string;
  }>(() => ({
    outletId: selected.outletId,
    categoryId: ALL_CATEGORY_ID,
  }));
  const [categorySheetOpen, setCategorySheetOpen] = useState(false);

  // Search is its own full-screen surface (as in the design), so it holds no
  // state here: opening it never touches the dining session, the cart, or the
  // restaurant selection.
  const [searchOpen, setSearchOpen] = useState(false);

  // The active category is the last one whose top has passed the sticky bar; if
  // none has yet, the guest is still at the top, which the picker calls "Semua".
  // A single IntersectionObserver per selection drives this — no scroll listener
  // — and the sticky bar's own height is excluded from the root so content
  // hidden under it never counts.
  useEffect(() => {
    const container = listRef.current;
    if (!container) return;

    const sections = Array.from(
      container.querySelectorAll<HTMLElement>("[data-category-id]"),
    );
    if (sections.length === 0) return;

    const outletId = selected.outletId;
    const activation = stickyChromeHeight() + SCROLL_GAP;
    const tops = new Map<string, number>();

    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          const id = (entry.target as HTMLElement).dataset.categoryId;
          if (!id) continue;
          if (entry.isIntersecting) tops.set(id, entry.boundingClientRect.top);
          else tops.delete(id);
        }

        let passed: string | null = null;
        let passedTop = Number.NEGATIVE_INFINITY;
        for (const [id, top] of tops) {
          if (top <= activation && top > passedTop) {
            passed = id;
            passedTop = top;
          }
        }
        setActive({ outletId, categoryId: passed ?? ALL_CATEGORY_ID });
      },
      // Only the region between the sticky bar and the upper part of the
      // viewport is observed, so a section counts once it reaches the bar.
      { rootMargin: `-${activation}px 0px -55% 0px`, threshold: 0 },
    );

    sections.forEach((section) => observer.observe(section));
    return () => {
      observer.disconnect();
      tops.clear();
    };
  }, [selected.outletId, categories]);

  const activeIsAll =
    active.outletId === selected.outletId &&
    active.categoryId === ALL_CATEGORY_ID;
  const activeCategory =
    (active.outletId === selected.outletId && !activeIsAll
      ? categories.find((category) => category.id === active.categoryId)
      : null) ?? categories[0];
  const activeLabel = activeIsAll
    ? ALL_CATEGORY_NAME
    : (activeCategory?.name ?? "");

  function scrollToCategory(id: string) {
    const container = listRef.current;
    const target = container?.querySelector<HTMLElement>(
      `[data-category-id="${CSS.escape(id)}"]`,
    );
    if (!target) return;
    setActive({ outletId: selected.outletId, categoryId: id });
    const top =
      target.getBoundingClientRect().top +
      window.scrollY -
      stickyChromeHeight() -
      SCROLL_GAP;
    window.scrollTo({ top, behavior: "smooth" });
  }

  /** "Semua": back to the very top, where the whole menu is shown from the start. */
  function scrollToAll() {
    setActive({ outletId: selected.outletId, categoryId: ALL_CATEGORY_ID });
    window.scrollTo({ top: 0, behavior: "smooth" });
  }

  const restaurantRecommendations = recommendations[selected.outletId] ?? [];

  return (
    <section className="flex flex-col gap-section">
      <MenuSearchBar onOpen={() => setSearchOpen(true)} />

      <ul className="divide-y divide-border/40 overflow-hidden rounded-md bg-card">
        <li>
          <button
            type="button"
            onClick={() => setSwitcherOpen(true)}
            aria-haspopup="dialog"
            aria-expanded={switcherOpen}
            aria-label={`Ganti restoran, saat ini ${selected.outletName}`}
            className="flex min-h-11 w-full items-center justify-between gap-gutter-md px-gutter-lg py-gutter-md text-left transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
          >
            <span className="flex items-center gap-gutter-md">
              {selected.logoUrl ? (
                <span className="flex size-5 shrink-0 overflow-hidden rounded-full bg-muted">
                  {/* eslint-disable-next-line @next/next/no-img-element */}
                  <img
                    src={selected.logoUrl}
                    alt=""
                    className="size-full object-cover"
                  />
                </span>
              ) : (
                <Store className="size-5 shrink-0 text-primary" aria-hidden />
              )}
              <span className="text-body-lg text-foreground">Outlet</span>
            </span>
            <span className="flex min-w-0 items-center gap-gutter-xs text-muted-foreground">
              <span className="truncate text-body-md">
                {selected.outletName}
              </span>
              <ChevronRight className="size-5 shrink-0" aria-hidden />
            </span>
          </button>
        </li>

        {categories.length > 0 ? (
          <li>
            <button
              type="button"
              onClick={() => setCategorySheetOpen(true)}
              aria-haspopup="dialog"
              aria-expanded={categorySheetOpen}
              aria-label={`Pilih kategori, saat ini ${activeLabel}`}
              className="flex min-h-11 w-full items-center justify-between gap-gutter-md px-gutter-lg py-gutter-md text-left transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
            >
              <span className="flex items-center gap-gutter-md">
                <BookOpen
                  className="size-5 shrink-0 text-primary"
                  aria-hidden
                />
                <span className="text-body-lg text-foreground">Kategori</span>
              </span>
              <span className="flex min-w-0 items-center gap-gutter-xs text-muted-foreground">
                <span className="truncate text-body-md">{activeLabel}</span>
                <ChevronRight className="size-5 shrink-0" aria-hidden />
              </span>
            </button>
          </li>
        ) : null}
      </ul>

      {restaurantRecommendations.length > 0 ? (
        <section className="flex flex-col gap-gutter-md">
          <h2 className="text-headline-md text-foreground">
            Rekomendasi {selected.outletName}
          </h2>
          <RecommendationRow
            items={restaurantRecommendations}
            disabled={!canOrder}
            onSelect={(item) =>
              item.hasOptions ? onConfigure(item) : onAdd(item)
            }
          />
        </section>
      ) : null}

      {categories.length === 0 ? (
        <p className="rounded-md bg-card p-gutter-lg text-body-md text-muted-foreground">
          Belum ada menu tersedia dari restoran ini.
        </p>
      ) : (
        <div ref={listRef} className="flex flex-col gap-section">
          {categories.map((category) => (
            <CategorySection
              key={category.id}
              category={category}
              canOrder={canOrder}
              onAdd={onAdd}
              onConfigure={onConfigure}
            />
          ))}

          {/* Infinite scroll: the sentinel asks for the next page as the guest
              nears the end, and the skeleton holds its place while it loads. */}
          {selected.hasMore && !loadingMore ? (
            <MenuPageSentinel onVisible={onLoadMore} />
          ) : null}
          {loadingMore ? <MenuPageSkeleton /> : null}
        </div>
      )}

      {switcherOpen ? (
        <RestaurantSheet
          restaurants={restaurants}
          selectedId={selected.outletId}
          onSelect={setSelectedId}
          onClose={() => setSwitcherOpen(false)}
        />
      ) : null}

      {categorySheetOpen ? (
        <CategorySheet
          restaurantName={selected.outletName}
          categories={categories}
          activeId={activeIsAll ? ALL_CATEGORY_ID : (activeCategory?.id ?? "")}
          onSelect={scrollToCategory}
          onSelectAll={scrollToAll}
          onClose={() => setCategorySheetOpen(false)}
        />
      ) : null}

      {searchOpen ? (
        <MenuSearchOverlay
          locationToken={locationToken}
          categories={categories}
          popular={restaurantRecommendations.map(toMenuItem)}
          canOrder={canOrder}
          onAdd={onAdd}
          onConfigure={onConfigure}
          onClose={() => setSearchOpen(false)}
        />
      ) : null}
    </section>
  );
}

/**
 * The sticky menu search field. It pins flush under the translucent nav bar and
 * stays there while the list scrolls, so search is always one tap away. It is a
 * field in appearance only: tapping opens the dedicated search surface, exactly
 * as the design does, rather than typing in place.
 *
 * The brand bar keeps a single height (52px) while the guest scrolls, so the
 * field pins to that one fixed offset — no runtime measurement, and the
 * anchored category scroll it feeds stays exact.
 */
function MenuSearchBar({ onOpen }: { onOpen: () => void }) {
  return (
    <div
      data-menu-search
      className="sticky top-13 z-20 -mx-page-margin bg-background/90 px-page-margin py-gutter-sm backdrop-blur-md"
    >
      <button
        type="button"
        onClick={onOpen}
        aria-haspopup="dialog"
        aria-label="Cari menu"
        className="relative flex min-h-11 w-full items-center rounded-full border border-border/40 bg-card py-gutter-sm pr-gutter-lg pl-10 text-left text-body-md text-muted-foreground transition-opacity ease-state-change outline-none focus-visible:border-primary focus-visible:ring-3 focus-visible:ring-primary/30 active:opacity-70"
      >
        <Search
          className="pointer-events-none absolute left-gutter-md size-5"
          aria-hidden
        />
        Cari menu...
      </button>
    </div>
  );
}

/** Query history kept on the device, so a returning guest sees their last searches. */
const SEARCH_HISTORY_KEY = "guest-menu-search-history";
const SEARCH_HISTORY_LIMIT = 5;

/** Hold before a keystroke becomes a search request (FR-01/FR-10, ADR-048). */
const SEARCH_DEBOUNCE_MS = 300;

function readSearchHistory(): string[] {
  try {
    const stored: unknown = JSON.parse(
      window.localStorage.getItem(SEARCH_HISTORY_KEY) ?? "[]",
    );
    return Array.isArray(stored)
      ? stored.filter((term): term is string => typeof term === "string")
      : [];
  } catch {
    // No history is a fine history: a blocked or full store is not an error.
    return [];
  }
}

function writeSearchHistory(history: string[]) {
  try {
    window.localStorage.setItem(SEARCH_HISTORY_KEY, JSON.stringify(history));
  } catch {
    // Search history is a convenience; losing it never blocks a search.
  }
}

/**
 * One finished search, keyed by the term and the category it answered (ADR-048):
 * a result only counts while both still match what the guest is asking for.
 */
type SearchResult = {
  term: string;
  categoryId: string;
  items?: PublicMenuItem[];
  failed?: true;
};

/**
 * The dedicated search surface the sticky field opens: a full-screen sheet with
 * its own pinned field and a "Batal" way out, then the guest's recent searches,
 * the restaurant's categories as suggestions, its popular products, and live
 * results as they type. Picking a result behaves exactly like picking it from
 * the menu — added straight to the cart, or sent to the configuration sheet
 * first — and always leaves the search behind.
 */
function MenuSearchOverlay({
  locationToken,
  categories,
  popular,
  canOrder,
  onAdd,
  onConfigure,
  onClose,
}: {
  locationToken: string;
  categories: PublicMenuCategory[];
  popular: PublicMenuItem[];
  canOrder: boolean;
  onAdd: (item: PublicMenuItem) => void;
  onConfigure: (item: PublicMenuItem) => void;
  onClose: () => void;
}) {
  const [query, setQuery] = useState("");
  // A suggestion chip scopes the search to its category; editing the term
  // releases the scope so free typing searches every category again.
  const [categoryFilter, setCategoryFilter] = useState("");
  const [history, setHistory] = useState<string[]>(readSearchHistory);
  const [result, setResult] = useState<SearchResult | null>(null);
  const [retryNonce, setRetryNonce] = useState(0);
  const term = query.trim();

  // Debounced server search (ADR-048). A 300 ms hold swallows keystrokes, and a
  // superseded request is aborted so a slow result for an old term cannot
  // overwrite the newest one. Two characters is the server's minimum, so a
  // shorter term never calls out.
  useEffect(() => {
    if (term.length < 2) return;

    const controller = new AbortController();
    const timer = setTimeout(() => {
      searchLocationMenu(locationToken, term, {
        signal: controller.signal,
        categoryId: categoryFilter || undefined,
      })
        .then((items) => setResult({ term, categoryId: categoryFilter, items }))
        .catch(() => {
          if (!controller.signal.aborted)
            setResult({ term, categoryId: categoryFilter, failed: true });
        });
    }, SEARCH_DEBOUNCE_MS);

    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [locationToken, term, categoryFilter, retryNonce]);

  // What to show is derived, never stored: only a result whose term and category
  // still match the field counts, and anything else is still loading.
  const current =
    result && result.term === term && result.categoryId === categoryFilter
      ? result
      : null;
  const searchState: "idle" | "loading" | "ready" | "error" =
    term.length < 2
      ? "idle"
      : current === null
        ? "loading"
        : current.failed
          ? "error"
          : "ready";
  const results = current?.items ?? [];

  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape") onClose();
    }
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [onClose]);

  /** Keeps the latest queries, most recent first, without duplicates. */
  function setHistoryTo(next: string[]) {
    setHistory(next);
    writeSearchHistory(next);
  }

  function remember(term: string) {
    const trimmed = term.trim();
    if (!trimmed) return;
    setHistoryTo(
      [trimmed, ...history.filter((entry) => entry !== trimmed)].slice(
        0,
        SEARCH_HISTORY_LIMIT,
      ),
    );
  }

  function choose(item: PublicMenuItem) {
    remember(query);
    onClose();
    if (item.hasOptions) onConfigure(item);
    else onAdd(item);
  }

  /** Clears the field and any category scope a suggestion chip had applied. */
  function clearSearch() {
    setQuery("");
    setCategoryFilter("");
  }

  /** Runs a term typed or recalled by the guest, always unscoped. */
  function searchTerm(next: string) {
    setCategoryFilter("");
    setQuery(next);
  }

  /** Scopes the search to one category, using its name as the visible term. */
  function searchCategory(category: PublicMenuCategory) {
    setCategoryFilter(category.id);
    setQuery(category.name);
  }

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Pencarian Menu"
      className="fixed inset-0 z-50 mx-auto flex max-w-md flex-col bg-background"
    >
      <div className="flex items-center gap-gutter-sm border-b border-border/30 bg-background/90 px-page-margin py-gutter-md backdrop-blur-md">
        <div className="relative flex flex-1 items-center">
          <Search
            className="pointer-events-none absolute left-gutter-md size-5 text-muted-foreground"
            aria-hidden
          />
          <input
            // The field is the reason the surface opened, so it takes focus.
            autoFocus
            type="search"
            value={query}
            onChange={(event) => searchTerm(event.target.value)}
            placeholder="Cari menu..."
            aria-label="Cari menu"
            className="min-h-11 w-full rounded-full border border-border/40 bg-card py-gutter-sm pr-10 pl-10 text-body-md text-foreground outline-none placeholder:text-muted-foreground focus-visible:border-primary focus-visible:ring-3 focus-visible:ring-primary/30 [&::-webkit-search-cancel-button]:hidden"
          />
          {query ? (
            <button
              type="button"
              onClick={clearSearch}
              aria-label="Hapus kata kunci"
              className="absolute right-gutter-sm flex size-7 items-center justify-center rounded-full bg-muted text-muted-foreground transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
            >
              <X className="size-4" aria-hidden />
            </button>
          ) : null}
        </div>
        <button
          type="button"
          onClick={onClose}
          className="shrink-0 py-gutter-sm text-label-lg text-primary transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-60"
        >
          Batal
        </button>
      </div>

      <div className="flex flex-1 flex-col gap-section overflow-y-auto px-page-margin py-gutter-lg pb-gutter-xl">
        {term.length >= 2 ? (
          searchState === "error" ? (
            <div className="flex flex-col items-center gap-gutter-sm rounded-md bg-card p-gutter-xl text-center">
              <SearchX className="size-7 text-muted-foreground" aria-hidden />
              <span className="text-headline-md text-foreground">
                Pencarian gagal
              </span>
              <span className="text-body-sm text-pretty text-muted-foreground">
                Periksa koneksi Anda lalu coba lagi.
              </span>
              <Button
                type="button"
                size="lg"
                variant="secondary"
                className="mt-gutter-xs rounded-full px-gutter-md text-label-md"
                onClick={() => setRetryNonce((nonce) => nonce + 1)}
              >
                Coba Lagi
              </Button>
            </div>
          ) : searchState === "loading" ? (
            <div className="flex flex-col gap-gutter-sm">
              <h2 className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase">
                Hasil Menu
              </h2>
              <ul className="flex flex-col gap-gutter-sm">
                {[0, 1, 2].map((row) => (
                  <li key={row} className="rounded-md bg-card p-gutter-lg">
                    <Skeleton className="h-20 w-full rounded" />
                  </li>
                ))}
              </ul>
            </div>
          ) : results.length > 0 ? (
            <div className="flex flex-col gap-gutter-sm">
              <h2 className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase">
                Hasil Menu
              </h2>
              <ul className="divide-y divide-border/40 overflow-hidden rounded-md bg-card">
                {results.map((item) => (
                  <MenuItemRow
                    key={item.id}
                    item={item}
                    showOutlet
                    canOrder={canOrder}
                    onAdd={choose}
                    onConfigure={choose}
                  />
                ))}
              </ul>
            </div>
          ) : (
            <div className="flex flex-col items-center gap-gutter-sm rounded-md bg-card p-gutter-xl text-center">
              <SearchX className="size-7 text-muted-foreground" aria-hidden />
              <span className="text-headline-md text-foreground">
                Menu tidak ditemukan
              </span>
              <span className="text-body-sm text-pretty text-muted-foreground">
                Coba kata kunci lain seperti nama menu atau bahannya.
              </span>
              <Button
                type="button"
                size="lg"
                variant="secondary"
                className="mt-gutter-xs rounded-full px-gutter-md text-label-md"
                onClick={clearSearch}
              >
                Reset Pencarian
              </Button>
            </div>
          )
        ) : (
          <>
            {history.length > 0 ? (
              <section
                aria-labelledby="search-history-heading"
                className="flex flex-col gap-gutter-sm"
              >
                <div className="flex items-center justify-between px-gutter-xs">
                  <h2
                    id="search-history-heading"
                    className="text-label-md tracking-wide text-muted-foreground uppercase"
                  >
                    Riwayat Pencarian
                  </h2>
                  <button
                    type="button"
                    onClick={() => setHistoryTo([])}
                    className="text-label-md text-primary transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-60"
                  >
                    Hapus Semua
                  </button>
                </div>
                <ul className="divide-y divide-border/40 overflow-hidden rounded-md bg-card">
                  {history.map((term) => (
                    <li key={term}>
                      <button
                        type="button"
                        onClick={() => searchTerm(term)}
                        className="flex min-h-11 w-full items-center gap-gutter-md px-gutter-lg py-gutter-md text-left transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
                      >
                        <History
                          className="size-4.5 shrink-0 text-muted-foreground"
                          aria-hidden
                        />
                        <span className="min-w-0 flex-1 truncate text-body-lg text-foreground">
                          {term}
                        </span>
                      </button>
                    </li>
                  ))}
                </ul>
              </section>
            ) : null}

            {categories.length > 0 ? (
              <section
                aria-labelledby="search-suggestions-heading"
                className="flex flex-col gap-gutter-sm"
              >
                <h2
                  id="search-suggestions-heading"
                  className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase"
                >
                  Saran Pencarian
                </h2>
                <div className="flex flex-wrap gap-gutter-sm">
                  {categories.map((category) => (
                    <button
                      key={category.id}
                      type="button"
                      onClick={() => searchCategory(category)}
                      className="rounded-full border border-border/40 bg-card px-gutter-md py-gutter-xs text-label-md text-foreground transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
                    >
                      {category.name}
                    </button>
                  ))}
                </div>
              </section>
            ) : null}

            {popular.length > 0 ? (
              <section
                aria-labelledby="search-popular-heading"
                className="flex flex-col gap-gutter-sm"
              >
                <h2
                  id="search-popular-heading"
                  className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase"
                >
                  Menu Populer
                </h2>
                <ul className="divide-y divide-border/40 overflow-hidden rounded-md bg-card">
                  {popular.map((item) => (
                    <MenuItemRow
                      key={item.id}
                      item={item}
                      canOrder={canOrder}
                      onAdd={choose}
                      onConfigure={choose}
                    />
                  ))}
                </ul>
              </section>
            ) : null}
          </>
        )}
      </div>
    </div>
  );
}

/** One category heading and its items, anchored for scroll navigation. */
function CategorySection({
  category,
  canOrder,
  onAdd,
  onConfigure,
}: {
  category: PublicMenuCategory;
  canOrder: boolean;
  onAdd: (item: PublicMenuItem) => void;
  onConfigure: (item: PublicMenuItem) => void;
}) {
  return (
    <div data-category-id={category.id} className="flex flex-col gap-gutter-sm">
      <h3 className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase">
        {category.name}
      </h3>
      <ul className="divide-y divide-border/40 overflow-hidden rounded-md bg-card">
        {category.items.map((item) => (
          <MenuItemRow
            key={item.id}
            item={item}
            canOrder={canOrder}
            onAdd={onAdd}
            onConfigure={onConfigure}
          />
        ))}
      </ul>
    </div>
  );
}

/**
 * Watches the end of the category list and asks for the next page as it comes
 * into view, so a long menu keeps filling in while the guest scrolls. It is
 * mounted only while the restaurant still has more categories and no request is
 * in flight, so clearing and re-mounting it after each page is what makes the
 * next page load exactly once (API.md §2).
 */
function MenuPageSentinel({ onVisible }: { onVisible: () => void }) {
  const ref = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    const node = ref.current;
    if (!node) return;

    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) onVisible();
      },
      // Start a little early, so the next page is ready before the guest arrives.
      { rootMargin: "400px 0px" },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [onVisible]);

  return <div ref={ref} aria-hidden className="h-px" />;
}

/** The placeholder shown while the next page of categories is on its way. */
function MenuPageSkeleton() {
  return (
    <div className="flex flex-col gap-section">
      <Skeleton className="h-5 w-40 rounded-md" />
      <Skeleton className="h-40 w-full rounded-md" />
    </div>
  );
}

/**
 * One unified-menu item: thumbnail, name, description, and price, with an
 * add-to-cart action. Items with variants/modifiers open the configuration
 * sheet instead of adding directly.
 */
function MenuItemRow({
  item,
  canOrder,
  showOutlet = false,
  onAdd,
  onConfigure,
}: {
  item: PublicMenuItem;
  canOrder: boolean;
  /** Labels the owning restaurant; search results span restaurants (ADR-048). */
  showOutlet?: boolean;
  onAdd: (item: PublicMenuItem) => void;
  onConfigure: (item: PublicMenuItem) => void;
}) {
  const [galleryOpen, setGalleryOpen] = useState(false);
  const images =
    item.images && item.images.length > 0
      ? item.images
      : item.imageUrl
        ? [item.imageUrl]
        : [];
  const cover = images[0];
  // A single image is shown as-is; two or more open the gallery on tap.
  const hasGallery = images.length > 1;

  return (
    <>
      <li className="flex items-start gap-gutter-md p-gutter-lg">
        <div className="relative size-20 shrink-0 overflow-hidden rounded bg-muted">
          {cover ? (
            hasGallery ? (
              <button
                type="button"
                onClick={() => setGalleryOpen(true)}
                aria-label={`Lihat ${images.length} gambar ${item.name}`}
                className="block size-full transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
              >
                {/* eslint-disable-next-line @next/next/no-img-element */}
                <img src={cover} alt="" className="size-full object-cover" />
                <span
                  aria-hidden
                  className="absolute right-1 bottom-1 rounded-full bg-foreground/70 px-gutter-xs py-0.5 text-label-sm text-card tabular-nums"
                >
                  {images.length}
                </span>
              </button>
            ) : (
              // eslint-disable-next-line @next/next/no-img-element
              <img src={cover} alt="" className="size-full object-cover" />
            )
          ) : (
            <span className="flex size-full items-center justify-center">
              <UtensilsCrossed
                className="size-5 text-muted-foreground"
                aria-hidden
              />
            </span>
          )}
        </div>
        <div className="flex min-w-0 flex-1 flex-col justify-between gap-gutter-md">
          <div className="flex flex-col gap-gutter-xs">
            <h3 className="text-headline-md text-foreground">{item.name}</h3>
            {showOutlet ? (
              <span className="text-label-md text-muted-foreground">
                {item.outletName}
              </span>
            ) : null}
            {item.description ? (
              <p className="line-clamp-2 text-body-sm text-muted-foreground">
                {item.description}
              </p>
            ) : null}
          </div>
          <div className="flex items-center justify-between gap-gutter-sm">
            <span className="text-label-lg text-foreground tabular-nums">
              {item.hasOptions
                ? `Mulai ${formatCurrency(item.priceAmount)}`
                : formatCurrency(item.priceAmount)}
            </span>
            {item.hasOptions ? (
              <Button
                type="button"
                size="lg"
                variant="secondary"
                className="shrink-0 rounded-full px-gutter-md text-label-md"
                disabled={!canOrder}
                onClick={() => onConfigure(item)}
              >
                <SlidersHorizontal aria-hidden />
                Pilih Opsi
              </Button>
            ) : (
              <Button
                type="button"
                size="lg"
                className="shrink-0 rounded-full px-gutter-md text-label-md"
                disabled={!canOrder}
                onClick={() => onAdd(item)}
              >
                <Plus aria-hidden />
                Tambah
              </Button>
            )}
          </div>
        </div>
      </li>

      {galleryOpen ? (
        <ImageGallery images={images} onClose={() => setGalleryOpen(false)} />
      ) : null}
    </>
  );
}

/**
 * The restaurant picker: a bottom sheet listing every restaurant assigned to the
 * location, highlighting the selected one. It follows the same sheet pattern as
 * the product configuration sheet (scrim, drag handle, Escape to close) and
 * scrolls when the location has many restaurants. Selecting one closes the sheet
 * and the caller swaps the visible menu — the cart and session are untouched.
 */
function RestaurantSheet({
  restaurants,
  selectedId,
  onSelect,
  onClose,
}: {
  restaurants: PublicMenuRestaurant[];
  selectedId: string;
  onSelect: (outletId: string) => void;
  onClose: () => void;
}) {
  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape") onClose();
    }
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [onClose]);

  return (
    <div className="fixed inset-0 z-50 mx-auto flex max-w-md flex-col justify-end">
      <button
        type="button"
        aria-label="Tutup daftar restoran"
        className="absolute inset-0 bg-foreground/40 backdrop-blur-xs"
        onClick={onClose}
      />

      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="restaurant-sheet-title"
        className="relative flex max-h-[70svh] w-full flex-col overflow-hidden rounded-t-xl bg-background px-page-margin pt-gutter-sm pb-gutter-xl shadow-xl"
      >
        <span className="mx-auto h-1 w-9 rounded-full bg-border" aria-hidden />

        <div className="flex items-center justify-between gap-gutter-sm pt-gutter-lg pb-gutter-md">
          <h2
            id="restaurant-sheet-title"
            className="text-headline-md text-foreground"
          >
            Pilih Restoran
          </h2>
          <button
            type="button"
            aria-label="Tutup"
            onClick={onClose}
            className="inline-flex size-8 shrink-0 items-center justify-center rounded-full bg-muted text-muted-foreground transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
          >
            <X className="size-4.5" aria-hidden />
          </button>
        </div>

        <ul className="flex min-h-0 flex-1 flex-col divide-y divide-border/40 overflow-y-auto rounded-md bg-card">
          {restaurants.map((restaurant) => {
            const isSelected = restaurant.outletId === selectedId;
            return (
              <li key={restaurant.outletId}>
                <button
                  type="button"
                  aria-current={isSelected}
                  onClick={() => {
                    onSelect(restaurant.outletId);
                    onClose();
                  }}
                  className="flex min-h-11 w-full items-center justify-between gap-gutter-md px-gutter-lg py-gutter-md text-left transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
                >
                  <span className="flex min-w-0 flex-1 items-center gap-gutter-md">
                    <span className="flex size-8 shrink-0 items-center justify-center overflow-hidden rounded-full bg-muted">
                      {restaurant.logoUrl ? (
                        /* eslint-disable-next-line @next/next/no-img-element */
                        <img
                          src={restaurant.logoUrl}
                          alt=""
                          className="size-full object-cover"
                        />
                      ) : (
                        <Store
                          className="size-4 text-muted-foreground"
                          aria-hidden
                        />
                      )}
                    </span>
                    <span className="min-w-0 flex-1 truncate text-body-lg text-foreground">
                      {restaurant.outletName}
                    </span>
                  </span>
                  {isSelected ? (
                    <Check
                      className="size-5 shrink-0 text-primary"
                      aria-hidden
                    />
                  ) : null}
                </button>
              </li>
            );
          })}
        </ul>
      </div>
    </div>
  );
}

/**
 * The category picker: a bottom sheet listing the selected restaurant's
 * categories, highlighting the active one. It always leads with "Semua" — the
 * top of the list — so the picker is never empty and the guest can jump back to
 * the start. Selecting a category closes the sheet and the caller scrolls to that
 * section, so products are never hidden — only navigated to.
 */
function CategorySheet({
  restaurantName,
  categories,
  activeId,
  onSelect,
  onSelectAll,
  onClose,
}: {
  restaurantName: string;
  categories: PublicMenuCategory[];
  activeId: string;
  onSelect: (id: string) => void;
  onSelectAll: () => void;
  onClose: () => void;
}) {
  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape") onClose();
    }
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [onClose]);

  return (
    <div className="fixed inset-0 z-50 mx-auto flex max-w-md flex-col justify-end">
      <button
        type="button"
        aria-label="Tutup daftar kategori"
        className="absolute inset-0 bg-foreground/40 backdrop-blur-xs"
        onClick={onClose}
      />

      <div
        role="dialog"
        aria-modal="true"
        aria-label={`Kategori ${restaurantName}`}
        className="relative flex max-h-[70svh] w-full flex-col overflow-hidden rounded-t-xl bg-background px-page-margin pt-gutter-sm pb-gutter-xl shadow-xl"
      >
        <span className="mx-auto h-1 w-9 rounded-full bg-border" aria-hidden />

        <div className="flex items-center justify-between gap-gutter-sm pt-gutter-lg pb-gutter-md">
          <div className="flex min-w-0 flex-col">
            <span className="text-label-sm text-muted-foreground">
              Kategori
            </span>
            <span className="truncate text-headline-md text-foreground">
              {restaurantName}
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

        <ul className="flex min-h-0 flex-1 flex-col divide-y divide-border/40 overflow-y-auto rounded-md bg-card">
          <li>
            <button
              type="button"
              aria-current={activeId === ALL_CATEGORY_ID}
              onClick={() => {
                onSelectAll();
                onClose();
              }}
              className="flex min-h-11 w-full items-center justify-between gap-gutter-md px-gutter-lg py-gutter-md text-left transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
            >
              <span className="min-w-0 flex-1 truncate text-body-lg text-foreground">
                {ALL_CATEGORY_NAME}
              </span>
              {activeId === ALL_CATEGORY_ID ? (
                <Check className="size-5 shrink-0 text-primary" aria-hidden />
              ) : null}
            </button>
          </li>
          {categories.map((category) => {
            const active = category.id === activeId;
            return (
              <li key={category.id}>
                <button
                  type="button"
                  aria-current={active}
                  onClick={() => {
                    onSelect(category.id);
                    onClose();
                  }}
                  className="flex min-h-11 w-full items-center justify-between gap-gutter-md px-gutter-lg py-gutter-md text-left transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
                >
                  <span className="min-w-0 flex-1 truncate text-body-lg text-foreground">
                    {category.name}
                  </span>
                  {active ? (
                    <Check
                      className="size-5 shrink-0 text-primary"
                      aria-hidden
                    />
                  ) : null}
                </button>
              </li>
            );
          })}
        </ul>
      </div>
    </div>
  );
}
