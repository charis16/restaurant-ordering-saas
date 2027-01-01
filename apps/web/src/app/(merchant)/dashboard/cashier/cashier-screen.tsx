"use client";

import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import {
  Armchair,
  Banknote,
  Check,
  ChevronDown,
  ChevronRight,
  CreditCard,
  LoaderCircle,
  Plus,
  QrCode,
  ReceiptText,
  Search,
  ShoppingBag,
  SquarePen,
  Store,
  UtensilsCrossed,
} from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { QuantityStepper } from "@/components/menu/quantity-stepper";
import { Modal } from "@/components/platform/modal";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import {
  createCounterOrder,
  fetchCategories,
  fetchLocations,
  fetchMenuItemOptions,
  fetchMenuItems,
  fetchOutlets,
  fetchTables,
  searchMenuItems,
} from "@/lib/api/merchant";
import {
  MAX_ITEM_NOTE_LENGTH,
  type Category,
  type CounterFulfillmentType,
  type CounterPaymentMethod,
  type MenuItem,
  type MenuItemOption,
  type MenuItemOptionGroup,
  type Outlet,
  type Table,
} from "@/lib/api/types";
import { formatAmountInput, formatCurrency } from "@/lib/format";
import {
  activeGroups,
  countIn,
  defaultSelection,
  selectionDelta,
} from "@/lib/menu-options";
import { cashierReceiptData, printReceipt } from "@/lib/receipt";
import { cn } from "@/lib/utils";

/**
 * The till (POS, 000022). The cashier rings up a walk-in or dine-in guest from
 * the outlet's live catalog, takes the money, and the submission records the
 * order with its collection already settled — so its parts go straight to the
 * kitchen queue and the nota can be printed from the response.
 *
 * The layout follows the Stitch "Warung Nusantara — Cashier POS" screen
 * (`screens/merchant-cashier`) exactly; the dashboard shell already provides
 * the sidebar, top bar and mobile navigation the screen assumes. Prices are
 * shown from the catalog and re-derived server-side, so what the till collects
 * is always the server's total (ADR-017, ADR-020).
 */

/** One line of the till's cart; options make two lines of the same item distinct. */
type CartLine = {
  key: string;
  item: MenuItem;
  optionIds: string[];
  options: MenuItemOption[];
  quantity: number;
  note: string;
};

/** Which tender the sheet collects with, before it is mapped to the API's code. */
type PayMethod = "cash" | "qris" | "edc";

const PAY_METHODS: {
  key: PayMethod;
  api: CounterPaymentMethod;
  label: string;
  hint: string;
  icon: typeof Banknote;
}[] = [
  {
    key: "cash",
    api: "CASH",
    label: "Tunai (Cash)",
    hint: "Hitung kembalian otomatis",
    icon: Banknote,
  },
  {
    key: "qris",
    api: "QRIS",
    label: "QRIS / E-Wallet",
    hint: "Tampilkan QR dinamis kasir",
    icon: QrCode,
  },
  {
    key: "edc",
    api: "EDC",
    label: "Kartu Debit / Kredit (EDC)",
    hint: "Verifikasi struk mesin EDC",
    icon: CreditCard,
  },
];

/** The API caps a page at 100 (`httpx.MaxPageLimit`); the cap bounds the walk. */
const MENU_PAGE_SIZE = 100;
const MENU_MAX_PAGES = 10;

/**
 * Search bounds, mirroring the server (ADR-049): the API applies the same
 * debounce-free floor and caps the page, so the client only has to avoid asking
 * for a search it knows is empty.
 */
const SEARCH_DEBOUNCE_MS = 250;
const SEARCH_MIN_RUNES = 2;
const SEARCH_RESULT_LIMIT = 50;

/**
 * The payment sheet's footer stacks the primary action above its cancel on a
 * phone (mobile screen) and joins them as a right-aligned row once the panel
 * becomes a centred dialog (desktop screen). The buttons arrive in the reverse
 * order, so `flex-col-reverse` is what lifts the primary one to the top.
 */
const PAY_FOOTER =
  "flex w-full flex-col-reverse gap-gutter-sm sm:w-auto sm:flex-row sm:items-center";

/** Two cart lines are the same only when the item *and* its options match. */
function lineKey(menuItemId: string, optionIds: string[]): string {
  return `${menuItemId}::${[...optionIds].sort().join(",")}`;
}

/** The price the server recomputes: base price plus the chosen option deltas. */
function lineUnitPrice(line: CartLine): number {
  return (
    line.item.priceAmount +
    line.options.reduce((sum, option) => sum + option.priceDeltaAmount, 0)
  );
}

function messageOf(cause: unknown, fallback: string): string {
  return cause instanceof ApiError ? cause.message : fallback;
}

/**
 * Pages through the outlet's whole catalog so the grid is never half a menu.
 * The endpoint pages by `page`/`limit` (`httpx.Pagination`); the cap bounds it.
 */
async function fetchAllMenuItems(outletId: string): Promise<MenuItem[]> {
  const items: MenuItem[] = [];
  for (let page = 1; page <= MENU_MAX_PAGES; page += 1) {
    const batch = await fetchMenuItems(outletId, {
      limit: MENU_PAGE_SIZE,
      page,
    });
    items.push(...batch);
    if (batch.length < MENU_PAGE_SIZE) break;
  }
  return items;
}

export default function CashierScreen() {
  const { activeTenantId, membership, can } = useSession();
  const toast = useToast();
  const canManage = can("order:manage");

  const [outlets, setOutlets] = useState<Outlet[] | null>(null);
  const [outletId, setOutletId] = useState<string | null>(null);

  /** The catalog, tagged by scope so a switch shows the loading state. */
  const [catalog, setCatalog] = useState<{
    key: string;
    categories: Category[];
    items: MenuItem[];
  } | null>(null);
  const [catalogError, setCatalogError] = useState<string | null>(null);
  const [busyItemId, setBusyItemId] = useState<string | null>(null);

  const [categoryId, setCategoryId] = useState("all");
  const [query, setQuery] = useState("");
  /** The debounced query the grid is actually showing results for. */
  const [search, setSearch] = useState("");
  /**
   * The last completed search, tagged with the outlet it belongs to. It is
   * deliberately not keyed by the term: while the next answer is in flight the
   * previous one stays on screen, so the grid never blinks empty mid-typing.
   */
  const [searchResults, setSearchResults] = useState<{
    outletId: string;
    items: MenuItem[];
  } | null>(null);

  const [tables, setTables] = useState<Table[]>([]);
  const [tableId, setTableId] = useState<string | null>(null);

  const [cart, setCart] = useState<CartLine[]>([]);
  const [customerName, setCustomerName] = useState("Tamu Walk-in");
  const [fulfillment, setFulfillment] =
    useState<CounterFulfillmentType>("DINE_IN");

  const [configuring, setConfiguring] = useState<{
    item: MenuItem;
    groups: MenuItemOptionGroup[];
  } | null>(null);
  const [payOpen, setPayOpen] = useState(false);
  /** The bill as a bottom sheet, for the narrow layout the dock opens it in. */
  const [billOpen, setBillOpen] = useState(false);
  /**
   * The sheets that open *from* the bill sheet: the table list, one line's
   * note, and the payment sheet. They live here rather than inside the bill, so
   * opening one closes the cart sheet first and two sheets are never stacked on
   * a phone.
   */
  const [pickingTable, setPickingTable] = useState(false);
  const [noteKey, setNoteKey] = useState<string | null>(null);
  /**
   * Whether the sheet currently layered over the bill was opened from it.
   * Closing that sheet then hands the cashier back to the bill, so changing a
   * table, writing a note or cancelling a payment never drops them out of the
   * order they were building. Opened from the wide layout's bill panel there is
   * nothing to hand back to, so it stays unset.
   */
  const [sheetFromBill, setSheetFromBill] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  /**
   * Minted once per bill: a double tap or a retried request then returns the
   * order the first attempt created instead of recording a second one (000022).
   */
  const idempotencyKeyRef = useRef(crypto.randomUUID());

  const catalogKey = `${activeTenantId ?? ""}|${outletId ?? ""}`;
  const items = catalog?.key === catalogKey ? catalog.items : [];
  const categories = catalog?.key === catalogKey ? catalog.categories : [];
  const catalogLoading =
    outlets !== null && outlets.length > 0 && catalog?.key !== catalogKey;
  const outlet = outlets?.find((entry) => entry.id === outletId) ?? null;

  // Browsing the grid is a client-side category filter over the catalog already
  // in memory, so switching category is instant; a search is answered by the
  // server, which is the only place that can match a typo (ADR-049).
  const searching = search.length >= SEARCH_MIN_RUNES;
  const matches =
    searchResults?.outletId === outletId ? searchResults.items : null;
  const visibleItems = searching
    ? (matches ?? [])
    : items.filter(
        (item) => categoryId === "all" || item.categoryId === categoryId,
      );
  const gridLoading = catalogLoading || (searching && matches === null);

  const subtotal = cart.reduce(
    (sum, line) => sum + lineUnitPrice(line) * line.quantity,
    0,
  );
  const itemCount = cart.reduce((sum, line) => sum + line.quantity, 0);

  // Outlets decide the catalog, so switching tenant or outlet restarts here.
  useEffect(() => {
    if (!activeTenantId || !canManage) return;

    let cancelled = false;
    void (async () => {
      try {
        const list = await fetchOutlets();
        if (cancelled) return;
        setOutlets(list);
        setOutletId((current) =>
          current && list.some((entry) => entry.id === current)
            ? current
            : (list[0]?.id ?? null),
        );
      } catch (cause) {
        if (cancelled) return;
        setOutlets([]);
        setCatalogError(messageOf(cause, "Outlet tidak dapat dimuat."));
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [activeTenantId, canManage]);

  // The till's product grid reads the outlet's own live catalog (ADR-020).
  useEffect(() => {
    if (!activeTenantId || !canManage || !outletId) return;

    let cancelled = false;
    const key = catalogKey;

    void (async () => {
      try {
        const [categoryList, itemList] = await Promise.all([
          fetchCategories(outletId),
          fetchAllMenuItems(outletId),
        ]);
        if (cancelled) return;
        setCatalog({
          key,
          categories: categoryList.filter((category) => category.isActive),
          items: itemList.filter((item) => item.isActive),
        });
        setCatalogError(null);
      } catch (cause) {
        if (cancelled) return;
        setCatalogError(messageOf(cause, "Menu tidak dapat dimuat."));
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [activeTenantId, canManage, outletId, catalogKey]);

  // A new outlet means a new bill: the previous cart can never be sold here.
  // Adjusted during render rather than from an effect, so the old cart is never
  // shown against the new outlet's catalog.
  const [billOutletId, setBillOutletId] = useState(outletId);
  if (billOutletId !== outletId) {
    setBillOutletId(outletId);
    setCart([]);
    setCategoryId("all");
    setQuery("");
    setSearch("");
  }

  // Typing is debounced so a search costs one request per pause, not one per
  // keystroke.
  useEffect(() => {
    const timer = setTimeout(() => setSearch(query.trim()), SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [query]);

  // The till searches server-side, so a spelling the cashier half-remembers
  // ("nasgor", "ayam bakr") still finds the item; the catalog loaded above only
  // answers the browse case. A superseded request is discarded, so the answer to
  // the last keystroke always wins over an earlier, slower one.
  useEffect(() => {
    if (!canManage || !outletId || search.length < SEARCH_MIN_RUNES) return;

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
  }, [canManage, outletId, search, categoryId, toast]);

  // The dining tables the cashier can seat a dine-in order at. They belong to
  // the tenant's active ordering location — the same one the API resolves the
  // order's location to, so the table always exists for the order.
  useEffect(() => {
    if (!activeTenantId || !canManage) return;

    let cancelled = false;
    void (async () => {
      try {
        const locations = await fetchLocations();
        if (cancelled) return;
        const active = locations.find((location) => location.isActive);
        setTables(active ? await fetchTables(active.id) : []);
      } catch {
        if (cancelled) return;
        setTables([]);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [activeTenantId, canManage]);

  const usableTables = tables.filter((table) => table.isActive);
  // The chosen seat is used only while it is still a valid table, so one that
  // disappears from the list falls back instead of blocking the order.
  const activeTableId =
    tableId && usableTables.some((table) => table.id === tableId)
      ? tableId
      : (usableTables[0]?.id ?? null);
  const selectedTable =
    usableTables.find((table) => table.id === activeTableId) ?? null;
  // Resolved from the cart, so a line deleted while its note sheet is up cannot
  // leave the sheet pointing at nothing.
  const noteLine = cart.find((line) => line.key === noteKey) ?? null;

  function cartQuantity(menuItemId: string): number {
    return cart.reduce(
      (sum, line) => (line.item.id === menuItemId ? sum + line.quantity : sum),
      0,
    );
  }

  function addToCart(item: MenuItem, options: MenuItemOption[]) {
    const key = lineKey(
      item.id,
      options.map((option) => option.id),
    );
    setCart((current) => {
      const existing = current.find((line) => line.key === key);
      if (existing) {
        return current.map((line) =>
          line.key === key ? { ...line, quantity: line.quantity + 1 } : line,
        );
      }
      return [
        ...current,
        {
          key,
          item,
          optionIds: options.map((option) => option.id),
          options,
          quantity: 1,
          note: "",
        },
      ];
    });
  }

  /** A required option group cannot be skipped, so it is chosen before adding. */
  async function chooseItem(item: MenuItem) {
    if (!item.isAvailable || busyItemId) return;

    setBusyItemId(item.id);
    try {
      const groups = activeGroups(await fetchMenuItemOptions(item.id));
      if (groups.length === 0) {
        addToCart(item, []);
        return;
      }
      setConfiguring({ item, groups });
    } catch (cause) {
      toast.error(messageOf(cause, "Opsi menu tidak dapat dimuat."));
    } finally {
      setBusyItemId(null);
    }
  }

  /** Sets a line's quantity outright; zero (the stepper's floor) drops it. */
  function setQuantity(key: string, quantity: number) {
    setCart((current) =>
      current.flatMap((line) => {
        if (line.key !== key) return [line];
        return quantity <= 0 ? [] : [{ ...line, quantity }];
      }),
    );
  }

  function setLineNote(key: string, note: string) {
    setCart((current) =>
      current.map((line) => (line.key === key ? { ...line, note } : line)),
    );
  }

  /**
   * Closes the sheet layered over the bill. When that sheet was opened from the
   * bill, the bill comes back with it, so the cashier lands where they left off
   * rather than on the catalog. A settled payment closes on its own instead,
   * because the bill behind it has already been cleared.
   */
  function closeOverlay() {
    setPickingTable(false);
    setNoteKey(null);
    setPayOpen(false);
    if (sheetFromBill) setBillOpen(true);
  }

  function resetOrder() {
    setCart([]);
    setCustomerName("Tamu Walk-in");
    idempotencyKeyRef.current = crypto.randomUUID();
  }

  async function submitOrder(method: CounterPaymentMethod) {
    if (!outletId || cart.length === 0) return;
    if (fulfillment === "DINE_IN" && !activeTableId) {
      toast.error("Pilih meja untuk pesanan dine-in.");
      return;
    }

    setSubmitting(true);
    try {
      const order = await createCounterOrder(outletId, {
        idempotencyKey: idempotencyKeyRef.current,
        fulfillmentType: fulfillment,
        customerName: customerName.trim() || undefined,
        tableId:
          fulfillment === "DINE_IN" ? (activeTableId ?? undefined) : undefined,
        paymentMethod: method,
        items: cart.map((line) => ({
          menuItemId: line.item.id,
          quantity: line.quantity,
          note: line.note.trim() || undefined,
          optionIds: line.optionIds,
        })),
      });

      toast.success(`${order.orderReference} tercatat · dikirim ke dapur`, {
        description: `${formatCurrency(order.amount)} diterima`,
      });
      // The guest is standing at the till, so the nota follows the sale.
      printReceipt(cashierReceiptData(order));
      setPayOpen(false);
      resetOrder();
    } catch (cause) {
      toast.error(messageOf(cause, "Pesanan tidak dapat dicatat. Coba lagi."));
    } finally {
      setSubmitting(false);
    }
  }

  if (!activeTenantId || !membership) {
    return (
      <NoticeState title="Pilih tenant terlebih dahulu">
        Pilih tenant aktif pada menu akun untuk membuka kasir.
      </NoticeState>
    );
  }

  if (!canManage) {
    return (
      <NoticeState title="Akses kasir diperlukan">
        Peran Anda tidak memiliki izin untuk mencatat pesanan di kasir.
      </NoticeState>
    );
  }

  // The bill is one panel in two presentations: beside the catalog once the
  // window has the width for it (desktop screen), inside the cart sheet behind
  // the floating dock on a phone (mobile screen). Both render the same
  // definition, so the two views can never drift apart. The fields associate
  // with their labels implicitly, so rendering the panel twice leaves no
  // duplicate element ids behind.
  const resetBill = (
    <button
      type="button"
      onClick={resetOrder}
      disabled={cart.length === 0}
      className="shrink-0 rounded-full bg-background px-gutter-sm py-1 text-label-sm text-muted-foreground transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:opacity-50"
    >
      Reset
    </button>
  );

  const billPanel = (
    <>
      <OrderTypeToggle value={fulfillment} onChange={setFulfillment} />

      <div className="grid grid-cols-2 gap-gutter-sm">
        <label className="flex min-w-0 flex-col gap-1">
          <span className="text-label-sm text-muted-foreground">
            Nama Pemesan
          </span>
          <Input
            value={customerName}
            onChange={(event) => setCustomerName(event.target.value)}
            className="min-h-10 rounded-lg border-border/30 bg-card px-3 text-body-sm lg:bg-background"
          />
        </label>

        {fulfillment === "DINE_IN" ? (
          <div className="flex min-w-0 flex-col gap-1">
            <span className="text-label-sm text-muted-foreground">
              Pilih Meja
            </span>
            {/* A field with a chevron rather than a native `<select>`: the
                browser painted the native menu away from the field inside the
                sheet, and nothing said the field opens anything. */}
            <button
              type="button"
              disabled={usableTables.length === 0}
              aria-haspopup="dialog"
              onClick={() => {
                setSheetFromBill(billOpen);
                setBillOpen(false);
                setPickingTable(true);
              }}
              className="flex min-h-10 w-full items-center justify-between gap-gutter-xs rounded-lg border border-border/30 bg-card px-3 text-body-sm text-foreground transition-opacity ease-state-change outline-none focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/30 active:opacity-70 disabled:opacity-50 lg:bg-background"
            >
              <span className="truncate">
                {selectedTable?.name ?? "Tidak ada meja"}
              </span>
              <ChevronDown
                className="size-4 shrink-0 text-muted-foreground"
                aria-hidden
              />
            </button>
          </div>
        ) : null}
      </div>

      <div className="flex flex-col gap-gutter-xs">
        <div className="flex items-center justify-between">
          <span className="text-label-sm tracking-wide text-muted-foreground uppercase">
            Daftar Item
          </span>
          <span className="text-label-sm text-primary tabular-nums">
            {itemCount} item
          </span>
        </div>

        <div className="flex max-h-64 flex-col gap-gutter-sm overflow-y-auto pr-1">
          {cart.length === 0 ? (
            <p className="py-gutter-md text-center text-body-sm text-muted-foreground">
              Belum ada menu dipilih. Ketuk menu di katalog.
            </p>
          ) : (
            cart.map((line) => (
              <CartRow
                key={line.key}
                line={line}
                onChangeQuantity={(quantity) => setQuantity(line.key, quantity)}
                onEditNote={() => {
                  setSheetFromBill(billOpen);
                  setBillOpen(false);
                  setNoteKey(line.key);
                }}
              />
            ))
          )}
        </div>
      </div>

      {/* ADR-017 keeps tax at zero, so the bill is the subtotal and the till
       * collects exactly what the server records and prints. */}
      <div className="flex flex-col gap-1.5 rounded-xl border border-border/20 bg-surface-container-low p-gutter-md">
        <div className="flex items-center justify-between text-body-sm text-muted-foreground">
          <span>Subtotal</span>
          <span className="tabular-nums">{formatCurrency(subtotal)}</span>
        </div>
        <div className="mt-1 flex items-center justify-between border-t border-border/30 pt-1.5">
          <span className="text-title-md text-foreground">Total Tagihan</span>
          <span className="text-headline-md text-primary tabular-nums">
            {formatCurrency(subtotal)}
          </span>
        </div>
      </div>
    </>
  );

  return (
    // `pb-16` clears the floating cart dock on narrow screens, where the shell
    // already reserves `pb-28` for its own bottom navigation.
    <section className="flex flex-col gap-gutter-lg pb-16 lg:pb-0">
      {/* The mobile screen carries its own compact header; the wide one keeps
          the desktop screen's longer copy and pill label. */}
      <div className="flex items-center justify-between gap-gutter-sm lg:items-end">
        <div className="flex min-w-0 flex-col gap-gutter-xs">
          <h1 className="text-display-lg-mobile tracking-tight text-balance text-foreground lg:text-display-lg">
            Kasir POS
          </h1>
          <p className="truncate text-body-sm text-muted-foreground lg:text-body-md">
            <span className="lg:hidden">
              Pesanan Baru · {membership.tenantName}
            </span>
            <span className="hidden lg:inline">
              Catat pesanan langsung untuk tamu walk-in atau dine-in di kasir.
            </span>
          </p>
        </div>

        <Link
          href="/dashboard/orders"
          className="inline-flex min-h-9 shrink-0 items-center gap-gutter-xs rounded-full border border-border/30 bg-card px-gutter-md text-label-sm text-foreground shadow-sm transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 lg:min-h-10 lg:border-0 lg:text-label-md"
        >
          <ReceiptText
            className="size-4 text-primary lg:text-muted-foreground"
            aria-hidden
          />
          <span className="lg:hidden">Antrean</span>
          <span className="hidden lg:inline">Lihat Antrean Order</span>
        </Link>
      </div>

      {catalogError ? (
        <Alert variant="destructive">
          <AlertTitle>Menu tidak dapat dimuat</AlertTitle>
          <AlertDescription>{catalogError}</AlertDescription>
        </Alert>
      ) : null}

      {outlets !== null && outlets.length === 0 ? (
        <NoticeState title="Belum ada outlet">
          Tambahkan outlet untuk mulai menerima pesanan di kasir.
        </NoticeState>
      ) : null}

      {outlets !== null && outlets.length > 0 ? (
        <>
          {/* Order mode & table strip (mobile screen). The wide layout keeps the
              same two controls inside the bill panel instead. */}
          <section
            aria-label="Mode pesanan"
            className="flex items-center justify-between gap-gutter-sm rounded-xl border border-border/20 bg-card p-gutter-sm shadow-sm lg:hidden"
          >
            <div className="flex-1">
              <OrderTypeToggle
                value={fulfillment}
                onChange={setFulfillment}
                compact
              />
            </div>

            {fulfillment === "DINE_IN" ? (
              <span className="flex shrink-0 items-center gap-1 rounded-full bg-secondary-container px-gutter-sm py-1.5 text-label-sm text-primary">
                <Armchair className="size-4" aria-hidden />
                {selectedTable?.name ?? "Pilih meja"}
              </span>
            ) : null}
          </section>

          <div className="grid grid-cols-1 items-start gap-gutter-lg xl:grid-cols-12">
            {/* Catalog: categories, search, and the product grid. */}
            <section
              aria-label="Katalog Menu Kasir"
              className="flex flex-col gap-gutter-md xl:col-span-7 2xl:col-span-8"
            >
              {/* Sticks under the shell header so the till can switch category or
                search without losing its place in a long catalog. The `before`
                strip shields the window between the header and the bar, where
                cards would otherwise slide past in full view. */}
              <div className="sticky top-20 z-20 flex flex-col justify-between gap-gutter-sm bg-background/85 py-gutter-sm backdrop-blur-md before:pointer-events-none before:absolute before:inset-x-0 before:-top-5 before:h-5 before:bg-background sm:flex-row sm:items-center">
                <div
                  role="group"
                  aria-label="Filter kategori"
                  className="order-2 no-scrollbar flex min-w-0 flex-1 items-center gap-gutter-xs overflow-x-auto sm:order-1"
                >
                  {[
                    { id: "all", name: "Semua" },
                    ...categories.map((category) => ({
                      id: category.id,
                      name: category.name,
                    })),
                  ].map((tab) => {
                    const active = tab.id === categoryId;
                    return (
                      <button
                        key={tab.id}
                        type="button"
                        aria-pressed={active}
                        onClick={() => setCategoryId(tab.id)}
                        className={cn(
                          "inline-flex min-h-9 shrink-0 items-center rounded-full px-gutter-md text-label-sm transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 lg:text-label-md",
                          active
                            ? "bg-secondary text-primary"
                            : "bg-card text-foreground shadow-sm hover:bg-muted/60",
                        )}
                      >
                        {tab.name}
                      </button>
                    );
                  })}
                </div>

                {/* Above the pills on a phone (mobile screen), beside them once
                  the row has width (desktop screen). */}
                <div className="relative order-1 w-full shrink-0 sm:order-2 sm:w-60">
                  <Search
                    className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-muted-foreground"
                    aria-hidden
                  />
                  <Input
                    type="search"
                    value={query}
                    onChange={(event) => setQuery(event.target.value)}
                    placeholder="Cari menu kasir..."
                    aria-label="Cari menu kasir"
                    className="min-h-10 rounded-full border-border/30 bg-card pr-4 pl-10 text-body-sm shadow-sm"
                  />
                </div>
              </div>

              {gridLoading ? (
                <MenuGridSkeleton />
              ) : visibleItems.length === 0 ? (
                <p className="rounded-xl border border-border/20 bg-card p-gutter-xl text-center text-body-md text-muted-foreground">
                  Tidak ada menu yang cocok. Coba kata kunci atau kategori lain.
                </p>
              ) : (
                /* Same bento board as the rest of the dashboard. The tiles here
                   are a fixed shape, so nothing fills a gap — the columns only
                   keep the catalog consistent with the other boards. */
                <div className="columns-2 gap-gutter-sm sm:columns-3 sm:gap-gutter-md">
                  {visibleItems.map((item) => (
                    <MenuCard
                      key={item.id}
                      item={item}
                      quantity={cartQuantity(item.id)}
                      busy={busyItemId === item.id}
                      onSelect={() => void chooseItem(item)}
                    />
                  ))}
                </div>
              )}
            </section>

            {/* The bill, beside the catalog. Below `lg` the shell's bottom bar
              and the floating dock take the narrow layout over, and the same
              panel opens as the cart sheet instead. */}
            <aside
              aria-label="Detail Pesanan Kasir"
              className="hidden flex-col gap-gutter-md rounded-xl border border-border/20 bg-card p-gutter-lg shadow-sm lg:flex xl:sticky xl:top-20 xl:col-span-5 2xl:col-span-4"
            >
              <div className="flex items-center justify-between gap-gutter-sm border-b border-border/20 pb-gutter-sm">
                <div className="min-w-0">
                  <h2 className="text-headline-md text-foreground">
                    Detail Pesanan
                  </h2>
                  <p className="truncate text-body-sm text-muted-foreground">
                    {outlet ? `Kasir · ${outlet.name}` : "Kasir"}
                  </p>
                </div>
                {resetBill}
              </div>

              {billPanel}

              <button
                type="button"
                disabled={cart.length === 0}
                onClick={() => {
                  // The panel is the wide layout's bill, not the sheet, so
                  // cancelling the payment has nothing to hand back to.
                  setSheetFromBill(false);
                  setPayOpen(true);
                }}
                className="inline-flex min-h-12 w-full items-center justify-center gap-gutter-xs rounded-full bg-primary px-gutter-lg text-label-lg text-primary-foreground shadow-sm transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:opacity-50"
              >
                <Banknote className="size-5" aria-hidden />
                Proses Pembayaran
              </button>
            </aside>
          </div>
        </>
      ) : null}

      {/* Floating cart dock (mobile screen). It rises from the bottom edge the
          moment the bill has something on it, and leaves again when it is
          emptied or the sidebar takes over, so it never rests over the menu as
          decoration. */}
      {itemCount > 0 ? (
        <div className="fixed right-page-margin bottom-24 left-page-margin z-30 lg:hidden">
          <div className="flex animate-in items-center justify-between gap-gutter-sm rounded-full border border-border/40 bg-card/95 p-1.5 pl-gutter-md shadow-xl backdrop-blur-md duration-300 ease-surface-enter fade-in slide-in-from-bottom-4 motion-reduce:animate-none">
            <button
              type="button"
              onClick={() => setBillOpen(true)}
              className="flex min-w-0 flex-1 items-center gap-gutter-sm rounded-full text-left transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
            >
              <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-secondary-container text-primary">
                <ShoppingBag className="size-5" aria-hidden />
              </span>
              <span className="flex min-w-0 flex-col">
                <span className="text-label-sm text-muted-foreground tabular-nums">
                  {itemCount} item
                </span>
                <span className="truncate text-title-md text-primary tabular-nums">
                  {formatCurrency(subtotal)}
                </span>
              </span>
            </button>

            <button
              type="button"
              onClick={() => setBillOpen(true)}
              className="inline-flex min-h-10 shrink-0 items-center justify-center gap-gutter-xs rounded-full bg-primary px-gutter-lg text-label-md text-primary-foreground transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
            >
              Detail & Bayar
              <ChevronRight className="size-4" aria-hidden />
            </button>
          </div>
        </div>
      ) : null}

      {/* The same bill, as the iOS bottom sheet the dock opens. */}
      <Modal
        open={billOpen}
        onClose={() => setBillOpen(false)}
        title="Detail Pesanan"
        description={
          outlet ? `Pesanan Baru · ${outlet.name}` : "Pesanan Baru · Kasir"
        }
        aside={resetBill}
        footer={
          /* The mobile screen keeps its two bill actions on one line, with the
             secondary action taking only what it needs. */
          <div className="flex w-full items-center gap-gutter-sm">
            <Button
              type="button"
              variant="ghost"
              onClick={() => setBillOpen(false)}
              className="min-h-12 shrink-0 rounded-full bg-card px-gutter-lg text-label-md text-foreground shadow-sm hover:bg-muted"
            >
              Tutup
            </Button>
            <Button
              type="button"
              onClick={() => {
                setSheetFromBill(billOpen);
                setBillOpen(false);
                setPayOpen(true);
              }}
              className="min-h-12 flex-1 rounded-full px-gutter-lg text-label-lg"
            >
              <Banknote aria-hidden />
              Proses Pembayaran
            </Button>
          </div>
        }
      >
        {billPanel}
      </Modal>

      {/* The table picker. The bill's "Pilih Meja" field opens this instead of a
          native `<select>`, whose menu the browser painted away from the field
          inside the sheet — here the list always appears in the sheet's place. */}
      {pickingTable ? (
        <Modal
          open
          onClose={closeOverlay}
          title="Pilih Meja"
          description="Meja untuk pesanan dine-in ini."
          footer={
            <Button
              type="button"
              variant="ghost"
              onClick={closeOverlay}
              className="min-h-11 rounded-full bg-card px-gutter-lg text-label-lg text-foreground shadow-sm hover:bg-muted"
            >
              Tutup
            </Button>
          }
        >
          {usableTables.length === 0 ? (
            <p className="rounded-md bg-card p-gutter-md text-center text-body-sm text-muted-foreground">
              Belum ada meja aktif pada outlet ini.
            </p>
          ) : (
            <ul className="flex flex-col divide-y divide-border/40 overflow-hidden rounded-md bg-card">
              {usableTables.map((table) => {
                const active = table.id === activeTableId;
                return (
                  <li key={table.id}>
                    <button
                      type="button"
                      aria-pressed={active}
                      onClick={() => {
                        setTableId(table.id);
                        closeOverlay();
                      }}
                      className="flex w-full items-center justify-between gap-gutter-md px-gutter-lg py-gutter-md text-left text-body-md text-foreground transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
                    >
                      <span className="truncate">{table.name}</span>
                      {active ? (
                        <Check
                          className="size-4.5 shrink-0 text-primary"
                          aria-hidden
                        />
                      ) : null}
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </Modal>
      ) : null}

      {noteLine ? (
        <NoteSheet
          key={noteLine.key}
          line={noteLine}
          onSave={(note) => {
            setLineNote(noteLine.key, note);
            closeOverlay();
          }}
          onClose={closeOverlay}
        />
      ) : null}

      {configuring ? (
        <ItemConfigSheet
          item={configuring.item}
          groups={configuring.groups}
          onAdd={(options) => {
            addToCart(configuring.item, options);
            setConfiguring(null);
          }}
          onClose={() => setConfiguring(null)}
        />
      ) : null}

      {payOpen ? (
        <CounterPaySheet
          total={subtotal}
          customerName={customerName}
          fulfillment={fulfillment}
          tableName={selectedTable?.name}
          submitting={submitting}
          onClose={closeOverlay}
          onSubmit={(method) => void submitOrder(method)}
        />
      ) : null}
    </section>
  );
}

/**
 * Dine-in / Takeaway switch. The roomy form fills the bill panel, which is the
 * only place the wide layout offers it (desktop screen); the compact one sits
 * in the order strip above the catalog on a phone (mobile screen).
 */
function OrderTypeToggle({
  value,
  onChange,
  compact = false,
}: {
  value: CounterFulfillmentType;
  onChange: (value: CounterFulfillmentType) => void;
  /** Tight padding and smaller label, for the phone's order strip. */
  compact?: boolean;
}) {
  const options: { value: CounterFulfillmentType; label: string }[] = [
    { value: "DINE_IN", label: "Dine-in" },
    { value: "TAKEAWAY", label: "Takeaway" },
  ];

  return (
    <div
      role="group"
      aria-label="Jenis pesanan"
      className={cn(
        "grid grid-cols-2 rounded-full border border-border/20 bg-background",
        compact ? "p-0.5" : "p-1",
      )}
    >
      {options.map((option) => {
        const active = option.value === value;

        return (
          <button
            key={option.value}
            type="button"
            aria-pressed={active}
            onClick={() => onChange(option.value)}
            className={cn(
              "rounded-full transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70",
              compact
                ? "px-gutter-sm py-1.5 text-label-sm"
                : "py-1.5 text-label-md",
              active
                ? "bg-card text-foreground shadow-sm"
                : "text-muted-foreground",
            )}
          >
            {option.label}
          </button>
        );
      })}
    </div>
  );
}

/**
 * One product tile: the item's cover (or a neutral stand-in — the catalog may
 * carry no photography), its price, and how many are already on the bill.
 */
function MenuCard({
  item,
  quantity,
  busy,
  onSelect,
}: {
  item: MenuItem;
  quantity: number;
  busy: boolean;
  onSelect: () => void;
}) {
  const onBill = quantity > 0;

  return (
    <button
      type="button"
      onClick={onSelect}
      disabled={!item.isAvailable || busy}
      className={cn(
        // `w-full` is load-bearing: a multicol board does not stretch its items
        // the way a grid does, and a button shrinks to fit its content.
        "mb-gutter-sm flex w-full break-inside-avoid flex-col justify-between overflow-hidden rounded-xl border bg-card text-left shadow-sm transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:opacity-60 sm:mb-gutter-md",
        onBill ? "border-primary" : "border-border/20",
      )}
    >
      <div className="relative aspect-[4/3] w-full overflow-hidden bg-muted">
        {item.imageUrl ? (
          // eslint-disable-next-line @next/next/no-img-element
          <img src={item.imageUrl} alt="" className="size-full object-cover" />
        ) : (
          <span className="flex size-full items-center justify-center">
            <UtensilsCrossed
              className="size-7 text-muted-foreground"
              aria-hidden
            />
          </span>
        )}

        {onBill ? (
          <span className="absolute top-2 right-2 rounded-full bg-primary px-2 py-0.5 text-label-sm text-primary-foreground tabular-nums shadow-sm">
            {quantity}x
          </span>
        ) : null}

        {busy ? (
          <span className="absolute inset-0 flex items-center justify-center bg-card/60">
            <LoaderCircle
              className="size-5 animate-spin text-primary"
              aria-hidden
            />
          </span>
        ) : null}
      </div>

      <div className="flex flex-col gap-1 p-gutter-sm">
        <h3 className="line-clamp-1 text-body-md font-semibold text-foreground">
          {item.name}
        </h3>
        <div className="flex items-center justify-between gap-1">
          <span className="text-label-md text-primary tabular-nums">
            {formatCurrency(item.priceAmount)}
          </span>
          <span className="text-label-sm text-muted-foreground">
            {item.isAvailable ? "Tersedia" : "Habis"}
          </span>
        </div>
      </div>
    </button>
  );
}

/**
 * One line of the bill, editable in place. The stepper is the shared
 * `QuantityStepper`, so a line on the till is adjusted exactly like one in the
 * guest cart, and the note is an affordance rather than a field: it opens the
 * note sheet, so writing one never grows the row or fights the phone keyboard.
 */
function CartRow({
  line,
  onChangeQuantity,
  onEditNote,
}: {
  line: CartLine;
  onChangeQuantity: (quantity: number) => void;
  onEditNote: () => void;
}) {
  const options = line.options.map((option) => option.name).join(", ");

  return (
    <div className="flex flex-col gap-gutter-sm rounded-lg border border-border/20 bg-background p-gutter-sm">
      <div className="flex items-start justify-between gap-gutter-sm">
        <div className="min-w-0">
          <p className="truncate text-body-md font-medium text-foreground">
            {line.item.name}
          </p>
          <p className="text-label-sm text-muted-foreground tabular-nums">
            {formatCurrency(lineUnitPrice(line))}
          </p>
          {options ? (
            <p className="text-label-sm text-muted-foreground">{options}</p>
          ) : null}
        </div>

        {/* `min={0}` keeps the stepper's minus usable on the last unit: pressing
            it there drops the line, which is the only way off the bill. */}
        <QuantityStepper
          value={line.quantity}
          onChange={onChangeQuantity}
          min={0}
          label={line.item.name}
        />
      </div>

      <button
        type="button"
        aria-label={
          line.note
            ? `Ubah catatan untuk ${line.item.name}`
            : `Tambah catatan untuk ${line.item.name}`
        }
        onClick={onEditNote}
        className="inline-flex w-fit max-w-full items-center gap-1 self-start text-label-sm text-primary transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
      >
        <SquarePen className="size-4 shrink-0" aria-hidden />
        <span className="min-w-0 truncate">
          {line.note ? line.note : "Tambah catatan (opsional)"}
        </span>
      </button>
    </div>
  );
}

/**
 * The per-line note editor as a sheet of its own. On a phone the note used to
 * be a field inside the bill sheet, where the keyboard covered the rest of the
 * bill; opening it separately mirrors the guest cart's note sheet, so a note is
 * written the same way in both flows. An empty string clears the note.
 */
function NoteSheet({
  line,
  onSave,
  onClose,
}: {
  line: CartLine;
  onSave: (note: string) => void;
  onClose: () => void;
}) {
  const [draft, setDraft] = useState(line.note);

  return (
    <Modal
      open
      onClose={onClose}
      title="Catatan Item"
      description={line.item.name}
      footer={
        <>
          {line.note ? (
            <Button
              type="button"
              variant="ghost"
              onClick={() => onSave("")}
              className="min-h-11 rounded-full px-gutter-lg text-label-lg text-destructive hover:bg-destructive/10"
            >
              Hapus catatan
            </Button>
          ) : (
            <Button
              type="button"
              variant="ghost"
              onClick={onClose}
              className="min-h-11 rounded-full bg-card px-gutter-lg text-label-lg text-foreground shadow-sm hover:bg-muted"
            >
              Batal
            </Button>
          )}
          <Button
            type="button"
            onClick={() => onSave(draft.trim())}
            className="min-h-11 flex-1 rounded-full px-gutter-lg text-label-lg"
          >
            Simpan Catatan
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-gutter-sm">
        <label
          htmlFor="counter-line-note"
          className="text-label-sm tracking-wide text-muted-foreground uppercase"
        >
          Catatan
        </label>
        <textarea
          id="counter-line-note"
          rows={3}
          autoFocus
          value={draft}
          maxLength={MAX_ITEM_NOTE_LENGTH}
          onChange={(event) => setDraft(event.target.value)}
          placeholder="Contoh: tanpa sambal, nasi setengah..."
          className="w-full resize-none rounded-md border border-border/30 bg-card p-gutter-md text-body-md text-foreground outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/30"
        />
        <div className="flex items-center justify-between gap-gutter-sm text-label-sm text-muted-foreground">
          <span>Hanya berlaku untuk baris ini.</span>
          <span className="shrink-0 tabular-nums">
            {draft.length}/{MAX_ITEM_NOTE_LENGTH}
          </span>
        </div>
      </div>
    </Modal>
  );
}

/**
 * The option sheet for an item that carries variant or modifier groups. It
 * enforces the same rules the API does, so a line can never be sent with an
 * unmet required group; the price previewed here is the price the server
 * recomputes when the order is recorded (ADR-020).
 */
function ItemConfigSheet({
  item,
  groups,
  onAdd,
  onClose,
}: {
  item: MenuItem;
  groups: MenuItemOptionGroup[];
  onAdd: (options: MenuItemOption[]) => void;
  onClose: () => void;
}) {
  const [selected, setSelected] = useState<string[]>(() =>
    defaultSelection(groups),
  );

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

  const unmet = groups.filter(
    (group) =>
      group.isRequired &&
      countIn(group, selected) < Math.max(1, group.minSelect),
  );
  const delta = selectionDelta(groups, selected);
  const chosen = groups.flatMap((group) =>
    group.options.filter((option) => selected.includes(option.id)),
  );

  return (
    <Modal
      open
      onClose={onClose}
      title={item.name}
      description={`Harga dasar ${formatCurrency(item.priceAmount)}`}
      aside={
        <>
          <span className="text-label-sm text-muted-foreground">
            Harga satuan
          </span>
          <span className="text-headline-md text-primary tabular-nums">
            {formatCurrency(item.priceAmount + delta)}
          </span>
        </>
      }
      footer={
        <>
          <Button
            type="button"
            variant="ghost"
            onClick={onClose}
            className="min-h-11 rounded-full bg-card px-gutter-lg text-label-lg text-foreground shadow-sm hover:bg-muted"
          >
            Batal
          </Button>
          <Button
            type="button"
            disabled={unmet.length > 0}
            onClick={() => onAdd(chosen)}
            className="min-h-11 flex-1 rounded-full px-gutter-lg text-label-lg"
          >
            <Plus aria-hidden />
            Tambah ke Keranjang
          </Button>
        </>
      }
    >
      {groups.map((group) => {
        const multiple = group.selectionType === "MULTIPLE";
        return (
          <div key={group.id} className="flex flex-col gap-gutter-sm">
            <h3 className="text-label-sm tracking-wide text-muted-foreground uppercase">
              {group.name}
              {group.isRequired ? " · wajib" : ""}
            </h3>

            <div className="flex flex-col divide-y divide-border/40 overflow-hidden rounded-md bg-card">
              {group.options.map((option) => {
                const active = selected.includes(option.id);
                return (
                  <button
                    key={option.id}
                    type="button"
                    role={multiple ? "checkbox" : "radio"}
                    aria-checked={active}
                    onClick={() => toggle(group, option.id)}
                    className="flex w-full items-center gap-gutter-md px-gutter-lg py-gutter-md text-left transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
                  >
                    <span
                      aria-hidden
                      className={cn(
                        "flex size-5 shrink-0 items-center justify-center transition-colors",
                        multiple ? "rounded-[6px]" : "rounded-full",
                        active ? "bg-primary" : "border-[1.5px] border-input",
                      )}
                    >
                      {active ? (
                        multiple ? (
                          <Check
                            className="size-3.5 text-primary-foreground"
                            aria-hidden
                          />
                        ) : (
                          <span className="size-2 rounded-full bg-primary-foreground" />
                        )
                      ) : null}
                    </span>

                    <span className="min-w-0 flex-1 text-body-md text-foreground">
                      {option.name}
                    </span>

                    {option.priceDeltaAmount > 0 ? (
                      <span className="shrink-0 text-body-md text-muted-foreground tabular-nums">
                        +{formatCurrency(option.priceDeltaAmount)}
                      </span>
                    ) : null}
                  </button>
                );
              })}
            </div>
          </div>
        );
      })}

      {unmet.length > 0 ? (
        <p className="text-label-sm text-destructive">
          Pilih opsi wajib terlebih dahulu:{" "}
          {unmet.map((group) => group.name).join(", ")}.
        </p>
      ) : null}
    </Modal>
  );
}

/**
 * The till's take-payment sheet. It collects the tender and, for cash, the
 * amount handed over, then hands both back to the screen — the order is only
 * written once the cashier confirms, so an abandoned sheet leaves nothing
 * behind (000022).
 */
function CounterPaySheet({
  total,
  customerName,
  fulfillment,
  tableName,
  submitting,
  onClose,
  onSubmit,
}: {
  total: number;
  customerName: string;
  fulfillment: CounterFulfillmentType;
  tableName?: string;
  submitting: boolean;
  onClose: () => void;
  onSubmit: (method: CounterPaymentMethod) => void;
}) {
  const [method, setMethod] = useState<PayMethod>("cash");
  /** What the guest handed over, as typed. `null` opens on the default note. */
  const [cashOverride, setCashOverride] = useState<string | null>(null);

  // Open on the note a guest would hand over — the next 50k above the bill — so
  // the common case needs no typing and the change line is meaningful at once.
  const cashInput = cashOverride ?? String(Math.ceil(total / 50_000) * 50_000);
  const received = Number.parseInt(cashInput || "0", 10) || 0;
  const change = Math.max(0, received - total);
  /** Cash that does not cover the bill cannot settle it (screen 2). */
  const shortOnCash = method === "cash" && received < total;
  const suggestions = [
    ...new Set([
      Math.ceil(total / 50_000) * 50_000,
      Math.ceil(total / 100_000) * 100_000,
    ]),
  ];

  const meta = [
    customerName.trim(),
    fulfillment === "DINE_IN"
      ? `Dine-in${tableName ? ` (${tableName})` : ""}`
      : "Takeaway",
  ]
    .filter(Boolean)
    .join(" · ");

  return (
    <Modal
      open
      onClose={onClose}
      title="Lanjutkan Pembayaran"
      description={meta}
      aside={
        <>
          <span className="text-label-sm text-muted-foreground">
            Total Tagihan
          </span>
          <span className="text-headline-md text-primary tabular-nums">
            {formatCurrency(total)}
          </span>
        </>
      }
      footer={
        <div className={PAY_FOOTER}>
          <Button
            type="button"
            variant="ghost"
            onClick={onClose}
            disabled={submitting}
            className="min-h-11 w-full rounded-full bg-card px-gutter-lg text-label-lg text-foreground shadow-sm hover:bg-muted sm:w-auto"
          >
            Batal
          </Button>
          <Button
            type="button"
            disabled={submitting || shortOnCash}
            onClick={() =>
              onSubmit(
                PAY_METHODS.find((entry) => entry.key === method)?.api ??
                  "CASH",
              )
            }
            className="min-h-11 w-full rounded-full px-gutter-lg text-label-lg sm:w-auto sm:flex-1"
          >
            {submitting ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : (
              <Banknote aria-hidden />
            )}
            Konfirmasi Pembayaran
          </Button>
        </div>
      }
    >
      <fieldset className="flex flex-col gap-gutter-sm">
        <legend className="mb-gutter-sm text-label-sm tracking-wide text-muted-foreground uppercase">
          Metode Pembayaran
        </legend>

        {PAY_METHODS.map((option) => {
          const Icon = option.icon;
          const selected = option.key === method;
          return (
            <label
              key={option.key}
              className={cn(
                "flex cursor-pointer items-center gap-gutter-md rounded-xl border bg-card p-gutter-md transition-colors ease-state-change",
                selected
                  ? "border-primary/60"
                  : "border-border/30 hover:bg-muted/40",
              )}
            >
              <input
                type="radio"
                name="counter-pay-method"
                value={option.key}
                checked={selected}
                onChange={() => setMethod(option.key)}
                className="size-4 shrink-0 accent-primary"
              />
              <span className="flex flex-1 items-center justify-between gap-gutter-md">
                <span className="flex flex-col">
                  <span className="text-title-md text-foreground">
                    {option.label}
                  </span>
                  <span className="text-body-sm text-muted-foreground">
                    {option.hint}
                  </span>
                </span>
                <Icon
                  className={cn(
                    "size-5 shrink-0",
                    selected ? "text-primary" : "text-muted-foreground",
                  )}
                  aria-hidden
                />
              </span>
            </label>
          );
        })}
      </fieldset>

      {method === "cash" ? (
        <div className="flex flex-col gap-gutter-sm rounded-xl border border-border/20 bg-card p-gutter-md">
          <label
            htmlFor="cash-received-input"
            className="text-label-sm text-muted-foreground"
          >
            Nominal Diterima
          </label>
          <Input
            id="cash-received-input"
            inputMode="numeric"
            autoComplete="off"
            value={formatAmountInput(cashInput)}
            onChange={(event) =>
              // The field keeps digits only; the grouping is display-only, so
              // typing straight through a separator still lands where it should.
              setCashOverride(event.target.value.replace(/\D/g, ""))
            }
            className="h-12 px-3 text-headline-md tabular-nums"
          />
          <div className="flex flex-wrap items-center gap-gutter-xs">
            <button
              type="button"
              onClick={() => setCashOverride(String(total))}
              className="rounded-full bg-secondary-container px-gutter-sm py-1 text-label-sm text-on-secondary-container transition-opacity ease-state-change active:opacity-70"
            >
              Uang Pas
            </button>
            {suggestions.map((amount) => (
              <button
                key={amount}
                type="button"
                onClick={() => setCashOverride(String(amount))}
                className="rounded-full border border-border/30 bg-background px-gutter-sm py-1 text-label-sm text-foreground tabular-nums transition-opacity ease-state-change active:opacity-70"
              >
                {formatCurrency(amount)}
              </button>
            ))}
          </div>
          <div className="flex items-center justify-between border-t border-border/20 pt-gutter-xs">
            <span className="text-body-md text-muted-foreground">
              Kembalian
            </span>
            <span className="text-headline-md text-success tabular-nums">
              {formatCurrency(change)}
            </span>
          </div>
        </div>
      ) : null}

      {method === "qris" ? (
        <div className="flex items-center gap-gutter-md rounded-xl border border-border/20 bg-card p-gutter-md">
          <span className="flex size-16 shrink-0 items-center justify-center rounded-lg border border-border/30 bg-background">
            <QrCode className="size-9 text-foreground" aria-hidden />
          </span>
          <p className="text-body-sm text-muted-foreground">
            Minta tamu memindai QRIS pada layar pelanggan, lalu tekan Konfirmasi
            Pembayaran setelah notifikasi masuk.
          </p>
        </div>
      ) : null}

      {method === "edc" ? (
        <div className="rounded-xl border border-border/20 bg-card p-gutter-md">
          <p className="text-body-sm text-muted-foreground">
            Proses kartu pada mesin EDC kasir dan pastikan transaksi berstatus
            Approved sebelum konfirmasi.
          </p>
        </div>
      ) : null}
    </Modal>
  );
}

/** Placeholder tiles while the outlet's catalog loads, matching the grid. */
function MenuGridSkeleton() {
  return (
    <div className="columns-2 gap-gutter-sm sm:columns-3 sm:gap-gutter-md">
      {Array.from({ length: 6 }, (_, index) => (
        <Skeleton
          key={index}
          className="mb-gutter-sm h-44 w-full break-inside-avoid rounded-xl sm:mb-gutter-md"
        />
      ))}
    </div>
  );
}

function NoticeState({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <section
      aria-label={title}
      className="flex flex-col items-center gap-gutter-sm rounded-xl border border-border/20 bg-card p-gutter-xl text-center"
    >
      <Store className="size-6 text-muted-foreground" aria-hidden />
      <h2 className="text-headline-md text-foreground">{title}</h2>
      <p className="max-w-sm text-body-md text-muted-foreground">{children}</p>
    </section>
  );
}
