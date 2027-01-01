"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import {
  Banknote,
  Bell,
  BellRing,
  CheckCircle2,
  ChevronDown,
  ClipboardList,
  CreditCard,
  LoaderCircle,
  MapPin,
  Printer,
  RefreshCw,
  ScanLine,
  Search,
  Store,
  UtensilsCrossed,
} from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { Pill, type PillTone } from "@/components/dashboard/pill";
import { Modal } from "@/components/platform/modal";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import {
  confirmCashPayment,
  fetchOutletSubOrderCounts,
  fetchOutletSubOrders,
  fetchOutlets,
  fetchSubOrder,
  fetchTables,
  lookupCashierOrder,
  subscribeMerchantPush,
  transferSubOrder,
  transitionSubOrder,
} from "@/lib/api/merchant";
import {
  SUB_ORDER_STATUS_LABELS,
  awaitingQrisPayment,
  type CashierOrder,
  type MerchantSubOrder,
  type MerchantSubOrderDetail,
  type Outlet,
  type SubOrderAction,
  type SubOrderCounts,
  type SubOrderPaymentState,
  type SubOrderStatus,
  type Table,
} from "@/lib/api/types";
import {
  formatAmountInput,
  formatCurrency,
  formatDateTime,
  formatTime,
} from "@/lib/format";
import {
  cashierReceiptData,
  printReceipt,
  subOrderReceiptData,
} from "@/lib/receipt";
import { usePushNotifications, type PushNotifications } from "@/lib/push";
import { cn } from "@/lib/utils";

/**
 * Merchant order management (Phase 5D). A merchant sees only its own outlet's
 * sub-orders and drives the documented lifecycle
 * (PENDING_CONFIRMATION → CONFIRMED → PREPARING → READY → COMPLETED, plus the
 * terminal REJECTED/CANCELLED from PENDING_CONFIRMATION). The API is the only
 * authority: an out-of-scope sub-order is NOT_FOUND and an illegal transition is
 * CONFLICT, so this page never relies on its own state to gate an action
 * (ADR-028/ADR-040).
 */

/**
 * The board's tab model (screen 1): four tabs over the order lifecycle, in the
 * order the order moves through them — Semua → Konfirmasi → Menunggu Bayar →
 * Selesai. Each tab maps to the API's `statuses`/`payment_state` filters rather
 * than exposing the seven raw lifecycle statuses.
 */
type BoardFilterKey = "all" | "confirmation" | "unpaid" | "completed";

type BoardFilter = {
  key: BoardFilterKey;
  label: string;
  statuses?: SubOrderStatus[];
  paymentState?: SubOrderPaymentState;
};

/**
 * The board's tabs, in lifecycle order: everything, then the orders waiting on
 * the merchant (a confirmation), then the ones waiting on money, then the ones
 * that are done. The first tab is the only unfiltered one, so the row doubles
 * as the order flow it slices.
 */
const BOARD_FILTERS: BoardFilter[] = [
  { key: "all", label: "Semua" },
  {
    key: "confirmation",
    label: "Konfirmasi",
    statuses: ["PENDING_CONFIRMATION"],
  },
  { key: "unpaid", label: "Menunggu Bayar", paymentState: "UNPAID" },
  { key: "completed", label: "Selesai", statuses: ["COMPLETED"] },
];

/**
 * The tab's tally from the outlet's counts (ADR-042/ADR-043). Counts ignore the
 * active status/payment filter, so every tab keeps its number while another is
 * selected. `null` while the first read is in flight, so a tab never flashes a
 * misleading zero.
 */
function boardFilterCount(
  filter: BoardFilter,
  counts: SubOrderCounts | null,
): number | null {
  if (!counts) return null;
  switch (filter.key) {
    case "all":
      return Object.values(counts.byStatus).reduce(
        (total, count) => total + (count ?? 0),
        0,
      );
    case "confirmation":
      return counts.byStatus.PENDING_CONFIRMATION ?? 0;
    case "unpaid":
      return counts.unpaid;
    case "completed":
      return counts.byStatus.COMPLETED ?? 0;
  }
}

/**
 * The fields the board's status column reads: where an order sits in its
 * lifecycle and whether either collection has settled. Both the list summary
 * and the detail satisfy it, so the card and the sheet share one wording.
 */
type OrderStatusView = Pick<
  MerchantSubOrder,
  "status" | "paymentStatus" | "onlinePaymentStatus"
>;

/**
 * Whether a sub-order still owes money, mirroring the API's `payment_state`
 * filter (ADR-043): neither collection is settled and the order is not in a
 * terminal state. Used to pick the "Bayar cepat" chips from the loaded list.
 */
function isUnpaid(order: OrderStatusView): boolean {
  return (
    order.paymentStatus !== "PAID" &&
    order.onlinePaymentStatus !== "PAID" &&
    order.status !== "CANCELLED" &&
    order.status !== "REJECTED"
  );
}

/**
 * The unpaid orders to offer as quick-pay chips, one per parent reference
 * (several restaurants share a reference but settle as one order), capped so
 * the strip stays scannable.
 */
function pendingPaymentOrders(orders: MerchantSubOrder[]): MerchantSubOrder[] {
  const seen = new Set<string>();
  const chips: MerchantSubOrder[] = [];
  for (const order of orders) {
    if (!isUnpaid(order) || !order.orderReference) continue;
    if (seen.has(order.orderReference)) continue;
    seen.add(order.orderReference);
    chips.push(order);
    if (chips.length >= MAX_ORDER_REFERENCES) break;
  }
  return chips;
}

function messageOf(cause: unknown, fallback: string): string {
  return cause instanceof ApiError ? cause.message : fallback;
}

/** A transfer refused because the destination table is already occupied (409). */
function isDestinationOccupied(cause: unknown): boolean {
  return (
    cause instanceof ApiError &&
    (cause.code === "DESTINATION_TABLE_OCCUPIED" || cause.status === 409)
  );
}

/** Server-enforced ceiling for an order transfer reason (apps/api). */
const MAX_TRANSFER_REASON_LENGTH = 500;

/** Shared styling for the reason field, matching the session transfer dialog. */
const REASON_FIELD_CLASS =
  "w-full resize-none rounded-lg border border-input bg-transparent px-2.5 py-1.5 text-base outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/30 disabled:opacity-50 md:text-sm";

/** iOS pill actions (UI-UX.md §3): filled primary, tonal error, quiet neutral. */
const ACTION_CLASS = "min-h-11 rounded-full px-gutter-lg text-label-lg";

/** Rows fetched per page; the list pane pulls the next page on scroll. */
const PAGE_SIZE = 10;

/** Delay before a typed search term is sent to the API. */
const SEARCH_DEBOUNCE_MS = 300;

/**
 * How often the board re-reads order state in the background. A settled payment
 * confirms a sub-order server-side, so the list and the open detail pick the
 * change up on their own instead of waiting for a manual reload (ADR-047,
 * amended).
 */
const POLL_INTERVAL_MS = 10_000;

/** Cap on the cashier reference suggestions, so the list stays scannable. */
const MAX_ORDER_REFERENCES = 10;

/**
 * How many "Bayar cepat" shortcuts the strip shows. The rest stay reachable
 * through the reference field, which is the strip's primary control.
 */
const QUICK_PAY_LIMIT = 3;

/**
 * Append the next page, dropping rows already on screen. The list is paginated
 * with OFFSET, so a sub-order created between two page requests shifts the
 * window and can appear on both pages; without this guard that would render two
 * <li> with the same key.
 */
function appendPage(
  current: MerchantSubOrder[],
  rows: MerchantSubOrder[],
): MerchantSubOrder[] {
  if (current.length === 0) return rows;
  const seen = new Set(current.map((order) => order.id));
  return [...current, ...rows.filter((order) => !seen.has(order.id))];
}

/**
 * The card's primary action (screen 1): an unpaid order awaiting confirmation
 * is settled at the cashier first, a finished order falls back to reprinting
 * the nota, and every other order advances along the lifecycle. Reject is never
 * the primary action because it needs a reason and lives in the detail sheet.
 */
type CardAction =
  | { kind: "pay"; label: string }
  | { kind: "print"; label: string }
  | { kind: "advance"; label: string; action: SubOrderAction }
  | { kind: "none" };

function cardPrimaryAction(order: MerchantSubOrder): CardAction {
  if (
    order.status === "PENDING_CONFIRMATION" &&
    isUnpaid(order) &&
    !awaitingQrisPayment(order)
  ) {
    return { kind: "pay", label: "Bayar Tagihan" };
  }

  if (order.status === "COMPLETED") {
    return { kind: "print", label: "Cetak Nota" };
  }

  const next = nextActions(order)[0];
  if (!next) return { kind: "none" };

  // The lifecycle labels are phrased for a full panel; the card shortens them.
  const label =
    next.action === "confirm"
      ? "Konfirmasi"
      : next.action === "complete"
        ? "Selesaikan"
        : next.label;

  return { kind: "advance", label, action: next.action };
}

export default function OrdersPage() {
  const { activeTenantId, membership, can } = useSession();
  const router = useRouter();
  const canView = can("order:view");
  const canManage = can("order:manage");
  // Cashier collection needs `payment:view` to find an order and
  // `payment:collect` to settle it (ADR-043, ADR-036).
  const canCollectPayment = can("payment:collect");

  const [outlets, setOutlets] = useState<Outlet[] | null>(null);
  const [outletId, setOutletId] = useState<string | null>(null);
  const [filter, setFilter] = useState<BoardFilterKey>("all");
  const [selectedId, setSelectedId] = useState<string | null>(null);
  /** The tab tallies, refreshed alongside the list (ADR-042/ADR-043). */
  const [counts, setCounts] = useState<SubOrderCounts | null>(null);
  /**
   * The cashier's quick-pay chips. Read on their own with the API's UNPAID
   * filter, so the strip lists the orders that still owe money whatever board
   * tab is open — it is the cashier's queue, not a slice of the board.
   */
  const [quickPay, setQuickPay] = useState<MerchantSubOrder[]>([]);

  /** Raw search input. */
  const [query, setQuery] = useState("");
  /** Debounced term actually sent to the API (ADR-042, server-side search). */
  const [search, setSearch] = useState("");
  /** Next page the list should hold; grows as staff scroll the list pane. */
  const [page, setPage] = useState(1);

  const [reloadToken, setReloadToken] = useState(0);
  const [listError, setListError] = useState<string | null>(null);
  // Accumulated result, tagged by scope so switching outlet/filter/search shows
  // the loading state instead of the previous list. Page 1 replaces, later
  // pages append so the pane grows 10 → 20 → 30 on scroll.
  const [list, setList] = useState<{
    key: string;
    orders: MerchantSubOrder[];
    page: number;
    hasMore: boolean;
  } | null>(null);

  // Debounce typing so the API is queried server-side only once the user pauses;
  // a new term always restarts from the first page.
  useEffect(() => {
    const timer = setTimeout(() => {
      setSearch(query.trim());
      setPage(1);
    }, SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [query]);

  const activeFilter =
    BOARD_FILTERS.find((entry) => entry.key === filter) ?? BOARD_FILTERS[0];
  const listKey = `${activeTenantId ?? ""}|${outletId ?? ""}|${filter}|${search}`;
  const orders = list?.key === listKey ? list.orders : null;
  const hasMore = list?.key === listKey ? list.hasMore : false;
  const searching = search !== "";
  const initialLoading = orders === null && listError === null;
  const loadingMore = list?.key === listKey && list.page < page;

  // Load the caller's outlets once per tenant, then default to the first one.
  useEffect(() => {
    if (!activeTenantId || !canView) return;

    let cancelled = false;
    void (async () => {
      try {
        const list = await fetchOutlets();
        if (cancelled) return;
        setOutlets(list);
        setOutletId((current) =>
          current && list.some((outlet) => outlet.id === current)
            ? current
            : (list[0]?.id ?? null),
        );
      } catch (cause) {
        if (cancelled) return;
        setOutlets([]);
        setListError(messageOf(cause, "Outlet tidak dapat dimuat."));
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [activeTenantId, canView]);

  // Load one page of the selected outlet's sub-orders (ADR-042). Page 1 replaces
  // the list; later pages append so the pane grows as staff scroll it.
  useEffect(() => {
    if (!activeTenantId || !canView || !outletId) return;

    let cancelled = false;
    const key = listKey;
    const target = page;

    void (async () => {
      try {
        const rows = await fetchOutletSubOrders(outletId, {
          statuses: activeFilter.statuses,
          paymentState: activeFilter.paymentState,
          search: search || undefined,
          page: target,
          limit: PAGE_SIZE,
        });
        if (cancelled) return;
        setList((current) =>
          current && current.key === key && target > 1
            ? {
                key,
                orders: appendPage(current.orders, rows),
                page: target,
                hasMore: rows.length === PAGE_SIZE,
              }
            : {
                key,
                orders: rows,
                page: target,
                hasMore: rows.length === PAGE_SIZE,
              },
        );
        setListError(null);
      } catch (cause) {
        if (cancelled) return;
        setList((current) =>
          current && current.key === key
            ? { ...current, page: target, hasMore: false }
            : { key, orders: [], page: target, hasMore: false },
        );
        setListError(messageOf(cause, "Pesanan tidak dapat dimuat."));
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [
    activeTenantId,
    canView,
    outletId,
    activeFilter,
    search,
    page,
    listKey,
    reloadToken,
  ]);

  /** Pull the next page when the list pane nears its bottom. */
  const loadMore = useCallback(() => {
    if (!hasMore || loadingMore) return;
    setPage((current) => current + 1);
  }, [hasMore, loadingMore]);

  // Refresh restarts from the first page so a reload never duplicates rows.
  const refresh = useCallback(() => {
    setPage(1);
    setReloadToken((token) => token + 1);
  }, []);

  // Background heartbeat (ADR-047, amended): a settled payment confirms a
  // sub-order — and drops it into the kitchen queue — server-side, so one slow
  // tick drives both the list and the open detail to re-read themselves without
  // anyone reloading the page.
  const [statusTick, setStatusTick] = useState(0);
  useEffect(() => {
    const timer = window.setInterval(
      () => setStatusTick((tick) => tick + 1),
      POLL_INTERVAL_MS,
    );
    return () => window.clearInterval(timer);
  }, []);

  // Re-read exactly the pages already on screen and replace them, so a silent
  // refresh keeps scroll position and selection (unlike refresh, which restarts
  // from page 1). Only the heartbeat triggers it — a scope or pagination change
  // is already handled by the load effect above — and a failed poll keeps the
  // last good list (ADR-047).
  const lastSilentTick = useRef(0);
  useEffect(() => {
    if (statusTick === lastSilentTick.current) return;
    lastSilentTick.current = statusTick;
    if (!activeTenantId || !canView || !outletId) return;

    const key = listKey;
    const pages = page;
    let cancelled = false;

    void (async () => {
      try {
        const rows: MerchantSubOrder[] = [];
        for (let target = 1; target <= pages; target++) {
          const chunk = await fetchOutletSubOrders(outletId, {
            statuses: activeFilter.statuses,
            paymentState: activeFilter.paymentState,
            search: search || undefined,
            page: target,
            limit: PAGE_SIZE,
          });
          rows.push(...chunk);
          if (chunk.length < PAGE_SIZE) break;
        }
        if (cancelled) return;
        setList((current) =>
          current && current.key === key
            ? { ...current, orders: rows }
            : current,
        );
        setListError(null);
      } catch {
        // Keep the last good list on screen.
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [
    statusTick,
    activeTenantId,
    canView,
    outletId,
    listKey,
    activeFilter,
    search,
    page,
  ]);

  // The tab tallies ignore the active filter, so one read keeps every tab's
  // number current while another is selected. It follows the same heartbeat as
  // the list, so a settled payment moves the counts without a manual reload
  // (ADR-042/ADR-043). A failed read keeps the last tallies on screen.
  useEffect(() => {
    if (!activeTenantId || !canView || !outletId) return;

    let cancelled = false;
    void (async () => {
      try {
        const next = await fetchOutletSubOrderCounts(outletId, {
          search: search || undefined,
        });
        if (!cancelled) setCounts(next);
      } catch {
        // Keep the last tallies.
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [activeTenantId, canView, outletId, search, statusTick]);

  // The cashier's quick-pay chips are their own read against the API's UNPAID
  // filter, so the strip keeps listing exactly the orders that still owe money
  // when the board switches tab. It follows the same heartbeat and reload as the
  // list, so a settled payment drops its chip without a manual refresh, and a
  // failed read keeps the last chips on screen (ADR-043).
  useEffect(() => {
    if (!activeTenantId || !canView || !canCollectPayment || !outletId) return;

    let cancelled = false;
    void (async () => {
      try {
        const rows = await fetchOutletSubOrders(outletId, {
          paymentState: "UNPAID",
          search: search || undefined,
          page: 1,
          limit: MAX_ORDER_REFERENCES,
        });
        if (!cancelled) setQuickPay(pendingPaymentOrders(rows));
      } catch {
        // Keep the last chips.
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [
    activeTenantId,
    canView,
    canCollectPayment,
    outletId,
    search,
    statusTick,
    reloadToken,
  ]);

  // Web Push (ADR-045): subscribe this device to order notifications and
  // refetch when a push arrives or the tab regains focus. Scoped to the active
  // tenant, so switching tenants re-points the device's subscription. There is
  // no on/off control — the prompt only asks for permission once.
  const push = usePushNotifications({
    subscribe: subscribeMerchantPush,
    onRefresh: refresh,
    syncKey: activeTenantId ?? "",
  });

  if (!activeTenantId || !membership) {
    return <NoTenantState />;
  }

  if (!canView) {
    return (
      <NoticeState title="Akses pesanan diperlukan">
        Peran Anda tidak memiliki izin untuk melihat pesanan. Minta owner atau
        manager tenant memberikan akses.
      </NoticeState>
    );
  }

  return (
    <>
      <section
        aria-label="Judul Halaman"
        className="flex flex-col justify-between gap-gutter-md sm:flex-row sm:items-end"
      >
        <div className="flex flex-col gap-gutter-xs">
          <h1 className="text-display-lg-mobile text-balance text-foreground lg:text-display-lg">
            Orders
          </h1>
          <p className="text-body-md text-pretty text-muted-foreground">
            Pantau antrean dapur, pembayaran kasir, dan status pesanan meja
            dalam satu tampilan kartu.
          </p>
        </div>

        <button
          type="button"
          onClick={() => router.push("/dashboard/cashier")}
          className="inline-flex min-h-11 shrink-0 items-center justify-center gap-gutter-xs rounded-full bg-primary px-gutter-lg text-label-lg text-primary-foreground shadow-sm transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
        >
          <Banknote className="size-4" aria-hidden />
          Order Kasir Baru
        </button>
      </section>

      {can("payment:view") ? (
        <CashierSection
          canCollect={canCollectPayment}
          pending={quickPay}
          unpaidCount={counts?.unpaid ?? null}
          onSettled={refresh}
        />
      ) : null}

      {outlets && outlets.length === 0 ? (
        <EmptyState
          icon={Store}
          title="Belum ada outlet"
          description="Tambahkan outlet untuk mulai menerima pesanan."
        />
      ) : null}

      {outlets && outlets.length > 0 ? (
        <section
          aria-label="Filter dan Pencarian Pesanan"
          className="sticky top-20 z-20 flex flex-col gap-gutter-md bg-background/85 py-gutter-sm backdrop-blur-md before:pointer-events-none before:absolute before:inset-x-0 before:-top-5 before:h-5 before:bg-background"
        >
          {outlets.length > 1 ? (
            <div className="flex flex-col gap-gutter-xs sm:max-w-xs">
              <label
                htmlFor="orders-outlet"
                className="text-label-sm tracking-wide text-muted-foreground uppercase"
              >
                Outlet
              </label>
              <Select
                id="orders-outlet"
                value={outletId ?? ""}
                onChange={(event) => {
                  setOutletId(event.target.value);
                  setSelectedId(null);
                  setCounts(null);
                  setPage(1);
                }}
              >
                {outlets.map((outlet) => (
                  <option key={outlet.id} value={outlet.id}>
                    {outlet.name}
                  </option>
                ))}
              </Select>
            </div>
          ) : null}

          <div className="flex flex-col gap-gutter-md lg:flex-row lg:items-center lg:justify-between">
            <div
              className="no-scrollbar flex items-center gap-gutter-xs overflow-x-auto"
              role="group"
              aria-label="Filter status"
            >
              {BOARD_FILTERS.map((entry) => {
                const active = entry.key === filter;
                const count = boardFilterCount(entry, counts);
                return (
                  <button
                    key={entry.key}
                    type="button"
                    aria-pressed={active}
                    onClick={() => {
                      setFilter(entry.key);
                      setPage(1);
                    }}
                    className={cn(
                      "inline-flex min-h-9 shrink-0 items-center rounded-full px-gutter-md text-label-md transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70",
                      active
                        ? "bg-secondary text-primary"
                        : "bg-card text-foreground shadow-sm hover:bg-muted/60",
                    )}
                  >
                    {entry.label}
                    {count !== null ? (
                      <span
                        className={cn(
                          "ml-1 tabular-nums",
                          active ? "text-primary/70" : "text-muted-foreground",
                        )}
                      >
                        ({count})
                      </span>
                    ) : null}
                  </button>
                );
              })}
            </div>

            <div className="relative w-full shrink-0 lg:w-72">
              <Search
                className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-muted-foreground"
                aria-hidden
              />
              <Input
                type="search"
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="Cari nama tamu, meja, atau ORD..."
                aria-label="Cari pesanan"
                className="min-h-10 rounded-full border-border/30 bg-card pr-4 pl-10 text-body-sm shadow-sm"
              />
            </div>
          </div>
        </section>
      ) : null}

      {listError ? (
        <Alert variant="destructive">
          <AlertTitle>Sebagian data gagal dimuat</AlertTitle>
          <AlertDescription className="flex flex-col items-start gap-3">
            <span>{listError}</span>
            <Button variant="outline" size="sm" onClick={refresh}>
              <RefreshCw aria-hidden />
              Coba lagi
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}

      {initialLoading && outletId ? <ListSkeleton /> : null}

      {orders ? (
        <OrdersContent
          orders={orders}
          selectedId={selectedId}
          onSelect={setSelectedId}
          canManage={canManage}
          canCollect={canCollectPayment}
          onChanged={refresh}
          refreshKey={statusTick}
          searching={searching}
          loadingMore={loadingMore}
          onLoadMore={loadMore}
        />
      ) : null}

      {/* Not part of the board design (screen 1): the one-time push permission
       * ask sits after the list so it never displaces the cashier strip. */}
      <OrderNotificationsPrompt push={push} />
    </>
  );
}

/**
 * The one-time allow prompt for merchant order notifications (ADR-045).
 * Notifications are automatic: once the browser grants permission the device is
 * subscribed and this disappears. There is deliberately no on/off toggle — a
 * button that could be clicked again risks turning notifications back off. So
 * this only ever asks: it renders while the permission is still unasked, and its
 * action requests it. A browser without push support, a server without VAPID
 * keys, or a site the user blocked renders nothing.
 */
function OrderNotificationsPrompt({ push }: { push: PushNotifications }) {
  const toast = useToast();
  const busy = push.state === "busy";

  useEffect(() => {
    if (push.error) toast.error(push.error);
  }, [push.error, toast]);

  if (push.state !== "prompt" && !busy) return null;

  return (
    <Alert className="bg-card">
      <BellRing aria-hidden />
      <AlertTitle>Jangan lewatkan pesanan baru</AlertTitle>
      <AlertDescription className="flex flex-col items-start gap-gutter-sm">
        <span>
          Izinkan notifikasi agar pesanan baru muncul otomatis di perangkat ini,
          tanpa perlu menyegarkan halaman.
        </span>
        <Button
          type="button"
          disabled={busy}
          onClick={() => void push.requestPermission()}
          className={ACTION_CLASS}
        >
          {busy ? (
            <LoaderCircle className="animate-spin" aria-hidden />
          ) : (
            <Bell aria-hidden />
          )}
          Izinkan notifikasi
        </Button>
      </AlertDescription>
    </Alert>
  );
}

/** "ORD-7KX92AZ4 · Table 03" — the identity staff scan the list for. */
function orderIdentity(order: MerchantSubOrder): string {
  return [order.orderReference || order.subOrderNumber, order.servingTableName]
    .filter(Boolean)
    .join(" · ");
}

/** "ORD-7KX92AZ4 · 11:42" — the meta line under the sheet's customer name. */
function orderMeta(order: MerchantSubOrder): string {
  return [
    order.orderReference || order.subOrderNumber,
    formatTime(order.createdAt),
  ]
    .filter(Boolean)
    .join(" · ");
}

/**
 * Cashier payment collection (Phase 6B, ADR-043), as the board's lookup strip
 * (screen 1): a badge of how many orders still owe money, the reference field,
 * and quick-tap chips for the orders with an unsettled bill — read with the
 * API's UNPAID filter, so the strip never follows the board's tab. Both the
 * field and a chip open the same pay sheet, which reads the server-derived
 * amount before settling. The reference is the only input — the client never
 * sends an amount — and the API is location-scoped, so an order outside the
 * caller's locations is NOT_FOUND (ADR-043).
 */
function CashierSection({
  canCollect,
  pending,
  unpaidCount,
  onSettled,
}: {
  canCollect: boolean;
  pending: MerchantSubOrder[];
  unpaidCount: number | null;
  onSettled: () => void;
}) {
  const [reference, setReference] = useState("");
  /** The reference whose pay sheet is open, or null when none is. */
  const [paying, setPaying] = useState<string | null>(null);
  const settled = unpaidCount === 0;

  return (
    <section
      id="kasir"
      aria-label="Pembayaran kasir"
      className="flex flex-col gap-gutter-md rounded-xl border border-border/20 bg-card p-gutter-md shadow-sm lg:p-gutter-lg"
    >
      <div className="flex flex-col gap-gutter-md lg:flex-row lg:items-center lg:justify-between">
        <div className="flex items-start gap-gutter-md sm:items-center">
          <span className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-primary-container text-on-primary-container">
            <Banknote className="size-5" aria-hidden />
          </span>
          <div className="flex min-w-0 flex-col gap-gutter-xs">
            <div className="flex flex-wrap items-center gap-gutter-sm">
              <h2 className="text-title-md text-foreground">
                Pembayaran Kasir
              </h2>
              {unpaidCount !== null ? (
                <span
                  className={cn(
                    "rounded-full px-gutter-sm py-0.5 text-label-sm",
                    settled
                      ? "bg-success-container text-on-success-container"
                      : "bg-error-container text-on-error-container",
                  )}
                >
                  {unpaidCount} Menunggu Bayar
                </span>
              ) : null}
            </div>
            <p className="text-body-sm text-muted-foreground">
              Masukkan kode pesanan atau pilih pesanan yang menunggu bayar.
            </p>
          </div>
        </div>

        <form
          onSubmit={(event) => {
            event.preventDefault();
            const term = reference.trim();
            if (term !== "") setPaying(term.toUpperCase());
          }}
          className="flex w-full items-center gap-gutter-sm lg:w-auto"
        >
          <div className="relative flex-1 lg:w-64">
            <ScanLine
              className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
              aria-hidden
            />
            <Input
              value={reference}
              onChange={(event) => setReference(event.target.value)}
              placeholder="Kode pesanan (cth. ORD-2409)"
              aria-label="Referensi pesanan"
              autoComplete="off"
              autoCapitalize="characters"
              spellCheck={false}
              className="min-h-10 rounded-full pr-3 pl-9 font-mono uppercase"
            />
          </div>
          <Button
            type="submit"
            disabled={reference.trim() === ""}
            className="min-h-10 shrink-0 rounded-full px-gutter-lg text-label-md"
          >
            Cari
          </Button>
        </form>
      </div>

      {pending.length > 0 ? (
        <div className="flex flex-wrap items-center gap-gutter-sm border-t border-border/20 pt-gutter-md">
          <span className="shrink-0 text-label-sm text-muted-foreground">
            Bayar cepat:
          </span>
          {/* Three shortcuts only: a strip of every unsettled order pushed the
              reference field off the first screen and read as a second board. */}
          <div className="flex flex-wrap items-center gap-gutter-xs">
            {pending.slice(0, QUICK_PAY_LIMIT).map((order) => (
              <button
                key={order.id}
                type="button"
                onClick={() => setPaying(order.orderReference)}
                className="inline-flex min-h-8 items-center gap-1.5 rounded-full border border-primary/20 bg-secondary px-gutter-md py-1.5 text-label-sm text-primary transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
              >
                <span className="font-semibold">{order.orderReference}</span>
                {order.servingTableName ? (
                  <>
                    <span aria-hidden>·</span>
                    <span>{order.servingTableName}</span>
                  </>
                ) : null}
                <span aria-hidden>·</span>
                <span className="tabular-nums">
                  {formatCurrency(order.subtotalAmount)}
                </span>
              </button>
            ))}
          </div>
        </div>
      ) : null}

      {paying ? (
        <CashierPaySheet
          key={paying}
          reference={paying}
          canCollect={canCollect}
          onClose={() => setPaying(null)}
          onSettled={() => {
            setPaying(null);
            setReference("");
            onSettled();
          }}
        />
      ) : null}
    </section>
  );
}

/**
 * The payment methods the cashier sheet offers (screen 1). Only cash settles
 * against the API's cashier collection (ADR-043), so QRIS and EDC are collected
 * at the till and recorded as a cashier settlement once the cashier confirms
 * the money arrived — the sheet never claims a provider it cannot see.
 */
type CashPayMethod = "cash" | "qris" | "edc";

const PAY_METHODS: {
  key: CashPayMethod;
  label: string;
  hint: string;
  icon: typeof Banknote;
}[] = [
  {
    key: "cash",
    label: "Tunai (Cash)",
    hint: "Hitung kembalian otomatis",
    icon: Banknote,
  },
  {
    key: "qris",
    label: "QRIS Kasir",
    hint: "Buat ulang kode QR dinamis",
    icon: ScanLine,
  },
  {
    key: "edc",
    label: "Kartu / EDC",
    hint: "Verifikasi mesin EDC kasir",
    icon: CreditCard,
  },
];

/**
 * Round cash suggestions for the chip row (screen 1): the next 50k and 100k
 * notes above the bill, which is what a guest actually hands over. Deduped so a
 * bill that is already a round note does not offer the same amount twice.
 */
function cashSuggestions(total: number): number[] {
  return [
    ...new Set([
      Math.ceil(total / 50_000) * 50_000,
      Math.ceil(total / 100_000) * 100_000,
    ]),
  ];
}

/**
 * Settle one parent order at the cashier (ADR-043). The sheet reads the
 * server-derived amount and the per-restaurant breakdown, then marks the whole
 * order paid with one explicit confirmation. Payment is separate from
 * fulfilment: confirming it never changes the order's status — the settled
 * payment is what auto-confirms the sub-orders server-side (ADR-047, amended).
 */
function CashierPaySheet({
  reference,
  canCollect,
  onClose,
  onSettled,
}: {
  reference: string;
  canCollect: boolean;
  onClose: () => void;
  onSettled: () => void;
}) {
  const toast = useToast();
  const [order, setOrder] = useState<CashierOrder | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [confirming, setConfirming] = useState(false);
  const [method, setMethod] = useState<CashPayMethod>("cash");
  /** What the guest handed over, as typed. `null` until the cashier edits it,
   * so the field opens on the default note without an effect. */
  const [cashOverride, setCashOverride] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const found = await lookupCashierOrder(reference);
        if (!cancelled) setOrder(found);
      } catch (cause) {
        if (!cancelled) {
          setError(messageOf(cause, "Pesanan tidak dapat ditemukan."));
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [reference]);

  async function confirm() {
    if (!order) return;

    setConfirming(true);
    try {
      // Idempotent server-side: a retry never double-settles the order (ADR-043).
      await confirmCashPayment(order.orderReference);
      toast.success(`${order.orderReference} ditandai lunas.`);
      onSettled();
    } catch (cause) {
      toast.error(
        messageOf(cause, "Pembayaran tidak dapat diproses. Coba lagi."),
      );
    } finally {
      setConfirming(false);
    }
  }

  const paid = order?.paymentStatus === "PAID";
  // Open on the note a guest would hand over — the next 50k above the bill — so
  // the common case needs no typing and the change line is meaningful at once.
  const cashInput =
    cashOverride ??
    String(order ? Math.ceil(order.amount / 50_000) * 50_000 : 0);
  const received = Number.parseInt(cashInput || "0", 10) || 0;
  const change = order ? Math.max(0, received - order.amount) : 0;
  /** Cash that does not cover the bill cannot settle it (screen 1). */
  const shortOnCash =
    method === "cash" && order !== null && received < order.amount;

  return (
    <Modal
      open
      onClose={onClose}
      title="Pembayaran Kasir"
      description={
        order
          ? [order.orderReference, order.customerName, order.servingTableName]
              .filter(Boolean)
              .join(" · ")
          : reference
      }
      aside={
        order ? (
          <>
            <span className="text-label-sm text-muted-foreground">Tagihan</span>
            <span className="text-headline-md text-primary tabular-nums">
              {formatCurrency(order.amount)}
            </span>
          </>
        ) : undefined
      }
      footer={
        // A settled order has nothing left to collect, so the footer drops back
        // to the receipt action (screen 1).
        paid || !canCollect ? (
          <>
            {order ? (
              <Button
                type="button"
                variant="ghost"
                onClick={() => printReceipt(cashierReceiptData(order))}
                className="min-h-11 rounded-full bg-card px-gutter-lg text-label-lg text-foreground shadow-sm hover:bg-muted"
              >
                <Printer aria-hidden />
                Cetak Nota
              </Button>
            ) : null}
            <Button
              type="button"
              variant="ghost"
              onClick={onClose}
              className="min-h-11 rounded-full px-gutter-lg text-label-lg"
            >
              Tutup
            </Button>
          </>
        ) : (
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
              disabled={!order || confirming || shortOnCash}
              onClick={() => void confirm()}
              className={cn(ACTION_CLASS, "flex-1")}
            >
              {confirming ? (
                <LoaderCircle className="animate-spin" aria-hidden />
              ) : (
                <CheckCircle2 aria-hidden />
              )}
              Konfirmasi Lunas
            </Button>
          </>
        )
      }
    >
      {error ? (
        <Alert variant="destructive">
          <AlertTitle>Pesanan tidak ditemukan</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      {!order && !error ? (
        <p
          className="flex items-center gap-gutter-sm text-body-md text-muted-foreground"
          role="status"
        >
          <LoaderCircle className="size-4 animate-spin" aria-hidden />
          Mencari pesanan…
        </p>
      ) : null}

      {order ? (
        <>
          {/* One restaurant needs no breakdown: its row would only repeat the
           * bill total now shown in the sheet header (screen 1 shows none). */}
          {order.subOrders.length > 1 ? (
            <div className="flex flex-col gap-gutter-sm">
              <h3 className="text-label-sm tracking-wide text-muted-foreground uppercase">
                Rincian per restoran
              </h3>
              <ul className="flex flex-col divide-y divide-border/40">
                {order.subOrders.map((part) => (
                  <li
                    key={part.restaurantName}
                    className="flex flex-col gap-gutter-xs py-gutter-sm first:pt-0"
                  >
                    <div className="flex items-center justify-between gap-gutter-md">
                      <span className="truncate text-body-lg text-foreground">
                        {part.restaurantName}
                      </span>
                      <span className="shrink-0 text-body-lg text-foreground tabular-nums">
                        {formatCurrency(part.subtotalAmount)}
                      </span>
                    </div>
                    <span className="text-body-sm text-muted-foreground">
                      {SUB_ORDER_STATUS_LABELS[part.status]}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}

          {!paid && canCollect ? (
            <>
              <fieldset className="flex flex-col gap-gutter-sm">
                <legend className="mb-gutter-sm text-label-sm tracking-wide text-muted-foreground uppercase">
                  Pilih Metode Bayar
                </legend>
                {PAY_METHODS.map((option) => {
                  const Icon = option.icon;
                  const selected = method === option.key;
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
                        name="cashier-pay-method"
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
                  <Label
                    htmlFor="cashier-cash-received"
                    className="text-label-sm text-muted-foreground"
                  >
                    Nominal Diterima
                  </Label>
                  <Input
                    id="cashier-cash-received"
                    inputMode="numeric"
                    autoComplete="off"
                    value={formatAmountInput(cashInput)}
                    onChange={(event) =>
                      // Digits only in state; the grouping is display-only, so
                      // typing straight through a separator still lands right.
                      setCashOverride(event.target.value.replace(/\D/g, ""))
                    }
                    className="h-12 px-3 text-headline-md tabular-nums"
                  />
                  <div className="flex flex-wrap items-center gap-gutter-xs">
                    <button
                      type="button"
                      onClick={() => setCashOverride(String(order.amount))}
                      className="rounded-full bg-secondary-container px-gutter-sm py-1 text-label-sm text-on-secondary-container transition-opacity ease-state-change active:opacity-70"
                    >
                      Uang Pas
                    </button>
                    {cashSuggestions(order.amount).map((amount) => (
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
                  <span className="flex size-14 shrink-0 items-center justify-center rounded-lg border border-border/30 bg-background">
                    <ScanLine className="size-7 text-foreground" aria-hidden />
                  </span>
                  <p className="text-body-sm text-muted-foreground">
                    Tampilkan QRIS baru ke tamu, lalu konfirmasi setelah status
                    pembayaran masuk.
                  </p>
                </div>
              ) : null}

              {method === "edc" ? (
                <div className="rounded-xl border border-border/20 bg-card p-gutter-md">
                  <p className="text-body-sm text-muted-foreground">
                    Pastikan transaksi pada mesin EDC kasir sudah Approved
                    sebelum konfirmasi.
                  </p>
                </div>
              ) : null}
            </>
          ) : null}

          {paid ? (
            <div className="flex flex-col gap-gutter-xs rounded-md bg-secondary px-gutter-md py-gutter-sm">
              <span className="flex items-center gap-gutter-sm text-label-md text-primary">
                <CheckCircle2 className="size-4 shrink-0" aria-hidden />
                Pembayaran diterima
              </span>
              {order.paidAt ? (
                <span className="text-body-sm text-muted-foreground tabular-nums">
                  {formatDateTime(order.paidAt)}
                  {order.paidBy ? ` · ${order.paidBy}` : ""}
                </span>
              ) : null}
            </div>
          ) : null}

          {!paid && !canCollect ? (
            <p className="text-body-md text-muted-foreground" role="status">
              Anda tidak memiliki izin untuk memproses pembayaran.
            </p>
          ) : null}
        </>
      ) : null}
    </Modal>
  );
}

function OrdersContent({
  orders,
  selectedId,
  onSelect,
  canManage,
  canCollect,
  onChanged,
  refreshKey,
  searching,
  loadingMore,
  onLoadMore,
}: {
  orders: MerchantSubOrder[];
  selectedId: string | null;
  onSelect: (id: string | null) => void;
  canManage: boolean;
  /** Whether the caller may settle a cashier payment for an unpaid card. */
  canCollect: boolean;
  onChanged: () => void;
  /** Background heartbeat that makes the open detail re-read itself. */
  refreshKey: number;
  searching: boolean;
  loadingMore: boolean;
  onLoadMore: () => void;
}) {
  const toast = useToast();
  const selected = orders.find((order) => order.id === selectedId) ?? null;
  /** Callback ref, so the observer attaches whenever the sentinel mounts — the
   * empty state swaps it out and back as the list fills. */
  const [sentinel, setSentinel] = useState<HTMLDivElement | null>(null);
  /** The order whose card action is in flight, so its button shows a spinner. */
  const [busyId, setBusyId] = useState<string | null>(null);
  /** The parent reference whose cashier pay sheet a card opened. */
  const [paying, setPaying] = useState<string | null>(null);

  // Keep the latest `onLoadMore` without re-creating the observer on each change.
  const loadMoreRef = useRef(onLoadMore);
  useEffect(() => {
    loadMoreRef.current = onLoadMore;
  }, [onLoadMore]);

  // Pull the next page when the bottom sentinel nears the viewport (10 → 20 →
  // 30 …). The sentinel sits below the grid on the page flow, so the page
  // scroll drives the paging rather than a nested pane.
  useEffect(() => {
    if (!sentinel) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          loadMoreRef.current();
        }
      },
      { rootMargin: "320px" },
    );
    observer.observe(sentinel);
    return () => observer.disconnect();
  }, [sentinel]);

  async function handleAction(order: MerchantSubOrder) {
    const action = cardPrimaryAction(order);

    if (action.kind === "pay") {
      if (order.orderReference) setPaying(order.orderReference);
      return;
    }

    if (action.kind === "print") {
      printReceipt(subOrderReceiptData(order));
      return;
    }

    if (action.kind !== "advance") return;

    setBusyId(order.id);
    try {
      const updated = await transitionSubOrder(order.id, action.action);
      // Confirming releases the ticket to the kitchen, so the item check list
      // goes to the printer in the same breath (see `printReceipt`).
      if (action.action === "confirm") {
        printReceipt(subOrderReceiptData(updated), "checklist");
      }
      toast.success(`${orderIdentity(order)} diperbarui.`);
      onChanged();
    } catch (cause) {
      toast.error(
        messageOf(
          cause,
          "Aksi tidak dapat diproses. Muat ulang lalu coba lagi.",
        ),
      );
    } finally {
      setBusyId(null);
    }
  }

  if (orders.length === 0) {
    return (
      <EmptyState
        icon={ClipboardList}
        title={searching ? "Tidak ada hasil" : "Belum ada pesanan"}
        description={
          searching
            ? "Tidak ada pesanan yang cocok dengan pencarian."
            : "Belum ada pesanan pada outlet ini."
        }
      />
    );
  }

  return (
    <>
      {/* Columns, not a row grid: cards differ in height by how much they carry,
          so a bento board keeps them packed instead of leaving the shorter
          card's space empty under each row. */}
      <section
        aria-label="Daftar Pesanan"
        className="columns-1 gap-gutter-lg md:columns-2 xl:columns-3"
      >
        {orders.map((order) => (
          <OrderCard
            key={order.id}
            order={order}
            busy={busyId === order.id}
            onOpen={() => onSelect(order.id)}
            onAction={() => void handleAction(order)}
          />
        ))}
      </section>

      {loadingMore ? (
        <p
          className="flex items-center justify-center gap-gutter-sm py-gutter-md text-body-sm text-muted-foreground"
          role="status"
        >
          <LoaderCircle className="size-4 animate-spin" aria-hidden />
          Memuat pesanan…
        </p>
      ) : null}

      <div ref={setSentinel} aria-hidden className="h-px w-full" />

      {/* The detail is one sheet on every screen: it never squeezes the card
       * grid, and a settled payment keeps it current through the heartbeat. */}
      {selected ? (
        <Modal
          open
          onClose={() => onSelect(null)}
          badge={
            // The redesign's 44px square badge assumes a short table code;
            // the app's labels ("VIP 01") are longer, so it grows the same way
            // the board cards already do instead of wrapping.
            <span
              className={cn(
                "flex h-11 min-w-11 items-center justify-center rounded-lg px-2 text-title-md whitespace-nowrap",
                orderBadgeClass(selected),
              )}
            >
              {selected.servingTableName || selected.itemCount}
            </span>
          }
          title={selected.customerName || orderIdentity(selected)}
          description={orderMeta(selected)}
          aside={
            <Pill tone={statusPillTone(selected)}>
              {cardStatusLabel(selected)}
            </Pill>
          }
          size="lg"
        >
          <SubOrderDetailPanel
            key={selected.id}
            subOrderId={selected.id}
            canManage={canManage}
            refreshKey={refreshKey}
            onChanged={onChanged}
            onClose={() => onSelect(null)}
          />
        </Modal>
      ) : null}

      {paying ? (
        <CashierPaySheet
          key={paying}
          reference={paying}
          canCollect={canCollect}
          onClose={() => setPaying(null)}
          onSettled={() => {
            setPaying(null);
            onChanged();
          }}
        />
      ) : null}
    </>
  );
}

/**
 * One order as a board card (screen 1): a table badge and identity header, the
 * itemized table, the total, and two actions — always "Lihat Detail", plus the
 * status-driven primary action. The card reads from the list summary, so it
 * never waits on a detail fetch to be actionable.
 */
function OrderCard({
  order,
  busy,
  onOpen,
  onAction,
}: {
  order: MerchantSubOrder;
  busy: boolean;
  onOpen: () => void;
  onAction: () => void;
}) {
  const action = cardPrimaryAction(order);
  const reference = order.orderReference || order.subOrderNumber;

  return (
    <article className="mb-gutter-lg flex break-inside-avoid flex-col justify-between gap-gutter-md rounded-xl border border-border/20 bg-card p-gutter-lg shadow-sm transition-transform ease-state-change hover:-translate-y-px">
      <div className="flex flex-col gap-gutter-md">
        <div className="flex items-start justify-between gap-gutter-sm">
          <div className="flex min-w-0 items-center gap-gutter-md">
            <span
              className={cn(
                "flex h-11 min-w-11 shrink-0 items-center justify-center rounded-lg px-2 text-title-md whitespace-nowrap",
                orderBadgeClass(order),
              )}
            >
              {order.servingTableName || order.itemCount}
            </span>
            <div className="flex min-w-0 flex-col">
              <h3 className="truncate text-title-md text-foreground">
                {order.customerName || reference}
              </h3>
              <p className="truncate text-body-sm text-muted-foreground tabular-nums">
                {order.customerName ? `${reference} · ` : ""}
                {formatTime(order.createdAt)}
              </p>
            </div>
          </div>
          <div className="flex shrink-0 flex-col items-end gap-gutter-xs">
            <Pill tone={statusPillTone(order)}>{cardStatusLabel(order)}</Pill>
            <span className="text-label-sm text-muted-foreground">
              {orderStatusDetail(order)}
            </span>
          </div>
        </div>

        {order.items.length > 0 ? (
          <div className="rounded-lg bg-surface-container-low/60 p-gutter-sm">
            <div className="mb-1 grid grid-cols-12 border-b border-border/30 pb-1.5 text-label-sm text-muted-foreground">
              <span className="col-span-6">Menu</span>
              <span className="col-span-2 text-center">Qty</span>
              <span className="col-span-4 text-right">Harga</span>
            </div>
            <ul className="flex flex-col">
              {order.items.map((item) => (
                <li
                  key={item.id}
                  className="grid grid-cols-12 items-center border-b border-border/20 py-1.5 text-body-sm last:border-b-0"
                >
                  <span className="col-span-6 truncate pr-gutter-sm text-foreground">
                    {item.name}
                  </span>
                  <span className="col-span-2 text-center text-muted-foreground tabular-nums">
                    {item.quantity}
                  </span>
                  <span className="col-span-4 text-right whitespace-nowrap text-foreground tabular-nums">
                    {formatCurrency(item.lineTotalAmount)}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        ) : null}
      </div>

      <div className="flex flex-col gap-gutter-md border-t border-border/20 pt-gutter-xs">
        <div className="flex items-center justify-between">
          <span className="text-body-md text-muted-foreground">Total</span>
          <span className="text-headline-md text-foreground tabular-nums">
            {formatCurrency(order.subtotalAmount)}
          </span>
        </div>

        <div className="grid grid-cols-2 gap-gutter-sm">
          <button
            type="button"
            onClick={onOpen}
            className="inline-flex min-h-10 items-center justify-center rounded-full border border-border/40 bg-background px-gutter-md text-label-md text-foreground transition-opacity ease-state-change outline-none hover:bg-muted/60 focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
          >
            Lihat Detail
          </button>
          {action.kind !== "none" ? (
            <button
              type="button"
              disabled={busy}
              onClick={onAction}
              className="inline-flex min-h-10 items-center justify-center gap-gutter-xs rounded-full bg-primary px-gutter-md text-label-md text-primary-foreground transition-opacity ease-state-change outline-none hover:bg-primary/90 focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:opacity-60"
            >
              {busy ? (
                <LoaderCircle className="size-4 animate-spin" aria-hidden />
              ) : null}
              {action.label}
            </button>
          ) : null}
        </div>
      </div>
    </article>
  );
}

function SubOrderDetailPanel({
  subOrderId,
  canManage,
  refreshKey,
  onChanged,
  onClose,
}: {
  subOrderId: string;
  canManage: boolean;
  refreshKey: number;
  onChanged: () => void;
  /** Dismisses the sheet (the footer's "Tutup"). */
  onClose: () => void;
}) {
  const toast = useToast();
  const [detail, setDetail] = useState<MerchantSubOrderDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  /** The action currently awaiting a required reason (reject). */
  const [reasonFor, setReasonFor] = useState<SubOrderAction | null>(null);
  const [reason, setReason] = useState("");

  /** Order-level table transfer (ADR-041): the destination-picker dialog. */
  const [transferOpen, setTransferOpen] = useState(false);
  const [transferBusy, setTransferBusy] = useState(false);
  const [transferFailure, setTransferFailure] = useState<{
    conflict: boolean;
    message: string;
  } | null>(null);

  // Load the detail, and re-read it on each background heartbeat so a settled
  // payment's automatic confirmation shows up here without a reload. The last
  // good detail stays on screen while a refresh is in flight, and a failed
  // refresh never replaces it (ADR-047, amended).
  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const loaded = await fetchSubOrder(subOrderId);
        if (cancelled) return;
        setDetail(loaded);
        setError(null);
      } catch (cause) {
        if (!cancelled)
          setError(messageOf(cause, "Detail tidak dapat dimuat."));
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [subOrderId, refreshKey]);

  async function run(action: SubOrderAction, actionReason?: string) {
    setBusy(true);
    try {
      const updated = await transitionSubOrder(
        subOrderId,
        action,
        actionReason,
      );
      setDetail(updated);
      setReasonFor(null);
      setReason("");
      onChanged();
      // A confirmed order is the kitchen's next ticket, so the item check list
      // is printed for the table without a second click.
      if (action === "confirm") {
        printReceipt(subOrderReceiptData(updated), "checklist");
      }
    } catch (cause) {
      toast.error(
        messageOf(
          cause,
          "Aksi tidak dapat diproses. Muat ulang lalu coba lagi.",
        ),
      );
    } finally {
      setBusy(false);
    }
  }

  async function handleTransfer(
    destinationTableId: string,
    transferReason: string,
  ) {
    setTransferBusy(true);
    setTransferFailure(null);
    try {
      const updated = await transferSubOrder(subOrderId, {
        destinationTableId,
        reason: transferReason.trim() || undefined,
      });
      setDetail(updated);
      setTransferOpen(false);
      onChanged();
    } catch (cause) {
      setTransferFailure({
        conflict: isDestinationOccupied(cause),
        message: messageOf(
          cause,
          "Pesanan tidak dapat dipindahkan ke meja tujuan.",
        ),
      });
    } finally {
      setTransferBusy(false);
    }
  }

  if (error && !detail) {
    return (
      <Alert variant="destructive">
        <AlertTitle>Gagal memuat detail</AlertTitle>
        <AlertDescription>{error}</AlertDescription>
      </Alert>
    );
  }

  if (!detail) {
    return <Skeleton className="h-72 w-full rounded-md" />;
  }

  const awaitingPayment = awaitingQrisPayment(detail);
  const actions = canManage ? nextActions(detail) : [];
  const transfers = detail.transfers ?? [];
  /** Parent order reference, falling back to the sub-order number if unset. */
  const reference = detail.orderReference || detail.subOrderNumber;

  return (
    <>
      <div className="flex flex-col gap-gutter-lg">
        {detail.note ? (
          <p className="rounded-md bg-background px-gutter-md py-gutter-sm text-body-md text-foreground">
            <span className="text-label-md">Catatan pelanggan: </span>
            {detail.note}
          </p>
        ) : null}

        {detail.status === "REJECTED" && detail.rejectionReason ? (
          <p className="rounded-md bg-error-container px-gutter-md py-gutter-sm text-body-md text-on-error-container">
            <span className="text-label-md">Alasan penolakan: </span>
            {detail.rejectionReason}
          </p>
        ) : null}

        {detail.status === "CANCELLED" && detail.cancellationReason ? (
          <p className="rounded-md bg-background px-gutter-md py-gutter-sm text-body-md text-foreground">
            <span className="text-label-md">Alasan pembatalan: </span>
            {detail.cancellationReason}
          </p>
        ) : null}

        <div className="flex flex-col gap-gutter-sm rounded-xl border border-border/20 bg-card p-gutter-md">
          <div className="flex items-center justify-between border-b border-border/30 pb-gutter-xs text-label-sm text-muted-foreground">
            <span>Menu Dipesan</span>
            <span>Subtotal</span>
          </div>

          <ul className="flex flex-col gap-gutter-sm">
            {detail.items.map((item) => (
              <li
                key={item.id}
                className="flex items-start justify-between gap-gutter-md"
              >
                <div className="flex min-w-0 flex-col gap-gutter-xs">
                  <span className="truncate text-body-md text-foreground">
                    {item.quantity}× {item.name}
                  </span>
                  {item.options.length > 0 ? (
                    <span className="text-body-sm text-muted-foreground">
                      {item.options
                        .map((option) => option.optionName)
                        .join(", ")}
                    </span>
                  ) : null}
                  {item.notes ? (
                    <span className="text-body-sm text-muted-foreground">
                      Catatan: {item.notes}
                    </span>
                  ) : null}
                </div>
                <span className="shrink-0 text-body-md text-foreground tabular-nums">
                  {formatCurrency(item.lineTotalAmount)}
                </span>
              </li>
            ))}
          </ul>

          <div className="flex items-center justify-between border-t border-border/30 pt-gutter-sm">
            <span className="text-title-md text-foreground">Total Tagihan</span>
            <span className="text-headline-md text-foreground tabular-nums">
              {formatCurrency(detail.subtotalAmount)}
            </span>
          </div>
        </div>

        {/* Table transfer & receipt tools (screen 1). */}
        <div className="grid grid-cols-1 gap-gutter-sm sm:grid-cols-2">
          {canManage ? (
            <div className="flex flex-col gap-1">
              <span className="text-label-sm text-muted-foreground">
                Transfer Meja
              </span>
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  setTransferFailure(null);
                  setTransferOpen(true);
                }}
                className="inline-flex min-h-10 items-center justify-between gap-gutter-sm rounded-lg border border-border/40 bg-card px-gutter-md text-body-sm text-foreground transition-opacity ease-state-change outline-none hover:bg-muted/60 focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
              >
                <span className="truncate">
                  {detail.servingTableName || "Pilih meja"}
                </span>
                <ChevronDown
                  className="size-4 shrink-0 text-muted-foreground"
                  aria-hidden
                />
              </button>
            </div>
          ) : null}

          <div className="flex flex-col justify-end gap-1">
            <button
              type="button"
              onClick={() => printReceipt(subOrderReceiptData(detail))}
              className="inline-flex min-h-10 items-center justify-center gap-gutter-xs rounded-lg border border-border/40 bg-card px-gutter-md text-label-md text-foreground transition-opacity ease-state-change outline-none hover:bg-muted/60 focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
            >
              <Printer className="size-4 text-muted-foreground" aria-hidden />
              Cetak Nota
            </button>
          </div>
        </div>

        {actions.length === 0 && canManage ? (
          <p className="text-body-md text-muted-foreground" role="status">
            {terminalMessage(detail.status)}
          </p>
        ) : null}

        {/* Footer actions (screen 1): the first action leads the row as the
         * filled primary, paired with "Tutup" — reversed on desktop, stacked
         * on phones. */}
        <div className="flex flex-col gap-gutter-md">
          <div className="flex flex-col gap-gutter-sm pt-gutter-xs sm:flex-row-reverse sm:items-center">
            {actions.map((item, index) => (
              <Button
                key={item.action}
                type="button"
                variant="ghost"
                disabled={busy || item.disabled}
                onClick={() =>
                  item.requiresReason
                    ? setReasonFor(item.action)
                    : void run(item.action)
                }
                className={cn(
                  ACTION_CLASS,
                  "w-full sm:w-auto",
                  // The filled intents restate their ink on hover: the ghost base
                  // carries `hover:text-foreground`, which would otherwise ink a
                  // filled label dark the moment the pointer lands on it.
                  item.variant === "destructive"
                    ? "bg-error-container text-on-error-container hover:bg-error-container/80 hover:text-on-error-container"
                    : index === 0
                      ? "bg-primary text-primary-foreground hover:bg-primary/90 hover:text-primary-foreground sm:flex-1"
                      : "bg-card text-foreground shadow-sm hover:bg-muted",
                )}
              >
                {busy && !item.requiresReason ? (
                  <LoaderCircle className="animate-spin" aria-hidden />
                ) : null}
                {item.label}
              </Button>
            ))}
            <Button
              type="button"
              variant="ghost"
              onClick={onClose}
              className={cn(
                ACTION_CLASS,
                "w-full bg-card text-foreground hover:bg-muted sm:w-auto",
              )}
            >
              Tutup
            </Button>
          </div>

          {awaitingPayment ? (
            <p className="text-body-sm text-muted-foreground" role="status">
              Konfirmasi aktif setelah pembayaran QRIS selesai atau pelanggan
              beralih ke pembayaran di kasir.
            </p>
          ) : null}

          {reasonFor ? (
            <div className="flex flex-col gap-gutter-sm rounded-md bg-background p-gutter-md">
              <label
                htmlFor="reject-reason"
                className="text-label-md text-muted-foreground"
              >
                Alasan penolakan (wajib)
              </label>
              <textarea
                id="reject-reason"
                value={reason}
                rows={2}
                maxLength={300}
                disabled={busy}
                placeholder="Mis. bahan habis"
                onChange={(event) => setReason(event.target.value)}
                className={REASON_FIELD_CLASS}
              />
              <div className="flex flex-col gap-gutter-sm sm:flex-row sm:items-center">
                <Button
                  type="button"
                  variant="ghost"
                  disabled={busy || reason.trim() === ""}
                  onClick={() => void run(reasonFor, reason.trim())}
                  className={cn(
                    ACTION_CLASS,
                    "w-full bg-error-container text-on-error-container hover:bg-error-container/80 hover:text-on-error-container sm:w-auto",
                  )}
                >
                  {busy ? (
                    <LoaderCircle className="animate-spin" aria-hidden />
                  ) : null}
                  Tolak pesanan
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  disabled={busy}
                  onClick={() => {
                    setReasonFor(null);
                    setReason("");
                  }}
                  className={cn(
                    ACTION_CLASS,
                    "w-full bg-card text-foreground shadow-sm hover:bg-muted sm:w-auto",
                  )}
                >
                  Kembali
                </Button>
              </div>
            </div>
          ) : null}
        </div>

        {transfers.length > 0 ? (
          <section className="flex flex-col gap-gutter-sm border-t border-border/40 pt-gutter-lg">
            <h3 className="text-label-sm tracking-wide text-muted-foreground uppercase">
              Riwayat transfer meja
            </h3>
            <ul className="flex flex-col divide-y divide-border/40">
              {transfers.map((transfer, index) => (
                <li
                  key={`${transfer.toTableId}-${transfer.createdAt}-${index}`}
                  className="flex flex-col gap-gutter-xs py-gutter-sm first:pt-0"
                >
                  <span className="text-body-md text-foreground">
                    {transfer.fromTableName
                      ? `${transfer.fromTableName} → `
                      : "→ "}
                    <span className="text-label-md">
                      {transfer.toTableName}
                    </span>
                  </span>
                  <span className="text-body-sm text-muted-foreground">
                    {formatDateTime(transfer.createdAt)}
                    {transfer.actorName ? ` · ${transfer.actorName}` : ""}
                  </span>
                  {transfer.reason ? (
                    <span className="text-body-sm text-muted-foreground">
                      Alasan: {transfer.reason}
                    </span>
                  ) : null}
                </li>
              ))}
            </ul>
          </section>
        ) : null}
      </div>

      {transferOpen ? (
        <TransferOrderDialog
          orderReference={reference}
          currentTableId={detail.servingTableId}
          currentTableName={detail.servingTableName}
          locationId={detail.locationId}
          busy={transferBusy}
          failure={transferFailure}
          onClose={() => {
            if (!transferBusy) setTransferOpen(false);
          }}
          onConfirm={(destinationTableId, transferReason) =>
            void handleTransfer(destinationTableId, transferReason)
          }
        />
      ) : null}
    </>
  );
}

/**
 * Move exactly one parent order to another table of the same ordering location
 * (ADR-041). Only the order's own location's tables are offered, so a transfer
 * can never cross locations. Tables that are inactive or already hold another
 * customer group's session cannot be picked; the API re-checks everything and
 * answers a conflict with 409. The order's identity, participant, sub-orders,
 * items, prices, and status are never touched.
 */
function TransferOrderDialog({
  orderReference,
  currentTableId,
  currentTableName,
  locationId,
  busy,
  failure,
  onClose,
  onConfirm,
}: {
  orderReference: string;
  currentTableId?: string;
  currentTableName?: string;
  locationId?: string;
  busy: boolean;
  failure: { conflict: boolean; message: string } | null;
  onClose: () => void;
  onConfirm: (destinationTableId: string, reason: string) => void;
}) {
  const [tables, setTables] = useState<Table[] | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [destinationId, setDestinationId] = useState("");
  const [reason, setReason] = useState("");

  useEffect(() => {
    if (!locationId) return;

    let cancelled = false;
    void (async () => {
      try {
        const rows = await fetchTables(locationId);
        if (!cancelled) setTables(rows);
      } catch (cause) {
        if (!cancelled)
          setLoadError(messageOf(cause, "Meja tidak dapat dimuat."));
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [locationId]);

  const destinations = (tables ?? []).filter(
    (table) => table.id !== currentTableId,
  );

  return (
    <Modal
      open
      onClose={onClose}
      title="Transfer pesanan"
      description={orderReference}
      footer={
        <>
          <Button
            type="button"
            variant="ghost"
            disabled={busy}
            onClick={onClose}
          >
            Batal
          </Button>
          <Button
            type="button"
            disabled={busy || destinationId === ""}
            onClick={() => onConfirm(destinationId, reason)}
          >
            {busy ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : null}
            Transfer pesanan
          </Button>
        </>
      }
    >
      <p className="text-body-md text-muted-foreground">
        Hanya pesanan ini yang dipindahkan ke meja lain di lokasi yang sama.
        Peserta, keranjang, pesanan lain, dan status pesanan ini tidak berubah.
      </p>

      <p className="flex items-center gap-gutter-xs text-body-md">
        <span className="text-muted-foreground">Dari</span>
        <MapPin
          className="size-3.5 shrink-0 text-muted-foreground"
          aria-hidden
        />
        <span className="truncate text-label-md">
          {currentTableName || "—"}
        </span>
      </p>

      {failure ? (
        <Alert variant="destructive">
          <AlertTitle>
            {failure.conflict ? "Meja tujuan tidak tersedia" : "Tindakan gagal"}
          </AlertTitle>
          <AlertDescription>
            {failure.message}
            {failure.conflict
              ? " Pilih meja lain atau tutup sesi di meja tujuan terlebih dahulu."
              : ""}
          </AlertDescription>
        </Alert>
      ) : null}

      {loadError ? (
        <Alert variant="destructive">
          <AlertTitle>Gagal memuat meja</AlertTitle>
          <AlertDescription>{loadError}</AlertDescription>
        </Alert>
      ) : null}

      {tables === null && !loadError ? (
        <p className="flex items-center gap-gutter-sm rounded-md bg-background p-gutter-md text-body-md text-muted-foreground">
          <LoaderCircle className="size-4 animate-spin" aria-hidden />
          Memuat meja…
        </p>
      ) : null}

      {tables !== null ? (
        destinations.length === 0 ? (
          <p className="rounded-md bg-background p-gutter-md text-body-md text-muted-foreground">
            Tidak ada meja lain di lokasi ini.
          </p>
        ) : (
          <div className="flex flex-col gap-gutter-xs">
            <span className="text-label-md text-muted-foreground">
              Meja tujuan
            </span>
            <ul className="flex flex-col gap-gutter-sm">
              {destinations.map((table) => {
                const occupied = Boolean(table.sessionId);
                const disabled = occupied || !table.isActive;
                const note = !table.isActive
                  ? "Meja nonaktif"
                  : occupied
                    ? "Ada sesi aktif"
                    : "Tersedia";
                return (
                  <li key={table.id}>
                    <button
                      type="button"
                      disabled={disabled}
                      aria-pressed={destinationId === table.id}
                      onClick={() => setDestinationId(table.id)}
                      className={cn(
                        "flex w-full items-center justify-between gap-gutter-md rounded-md bg-background px-gutter-md py-gutter-sm text-left transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
                        destinationId === table.id
                          ? "ring-1 ring-primary"
                          : "hover:bg-muted/60",
                        disabled && "cursor-not-allowed opacity-60",
                      )}
                    >
                      <span className="truncate text-label-md text-foreground">
                        {table.name}
                      </span>
                      <Pill tone={disabled ? "neutral" : "tonal"}>{note}</Pill>
                    </button>
                  </li>
                );
              })}
            </ul>
          </div>
        )
      ) : null}

      <div className="flex flex-col gap-gutter-xs">
        <Label htmlFor="order-transfer-reason">Alasan (opsional)</Label>
        <textarea
          id="order-transfer-reason"
          value={reason}
          rows={2}
          maxLength={MAX_TRANSFER_REASON_LENGTH}
          disabled={busy}
          placeholder="Mis. pelanggan pindah meja"
          onChange={(event) => setReason(event.target.value)}
          className={REASON_FIELD_CLASS}
        />
      </div>
    </Modal>
  );
}

type NextAction = {
  action: SubOrderAction;
  label: string;
  variant?: "default" | "destructive" | "outline";
  /** Reject must carry a reason, so it opens the reason form first. */
  requiresReason?: boolean;
  /** Offered but not yet applicable; the API would refuse it (ADR-047). */
  disabled?: boolean;
};

/**
 * The lifecycle actions legal from a status (mirrors ADR-040 server-side). A
 * confirm is offered but disabled while the parent order still awaits its online
 * QRIS payment: the API refuses that transition too, so the disabled button
 * states the rule before the merchant tries it (ADR-047).
 *
 * The merchant never refuses an order: one in the cashier queue ("Bayar Kasir")
 * is about to be paid at the counter, and one whose money already arrived cannot
 * be rejected either — the API refuses that too, since the remedy there is an
 * off-system refund. Reject is therefore not offered from the board; the
 * transition itself stays available server-side (ADR-040).
 */
function nextActions(order: OrderStatusView): NextAction[] {
  switch (order.status) {
    case "PENDING_CONFIRMATION":
      return [
        {
          action: "confirm",
          label: "Konfirmasi Pesanan",
          disabled: awaitingQrisPayment(order),
        },
      ];
    case "CONFIRMED":
      return [{ action: "start-preparing", label: "Mulai siapkan" }];
    case "PREPARING":
      return [
        { action: "mark-ready", label: "Tandai siap", variant: "outline" },
      ];
    case "READY":
      return [{ action: "complete", label: "Selesaikan" }];
    default:
      return [];
  }
}

function terminalMessage(status: SubOrderStatus): string {
  switch (status) {
    case "COMPLETED":
      return "Pesanan ini sudah selesai.";
    case "REJECTED":
      return "Pesanan ini sudah ditolak.";
    case "CANCELLED":
      return "Pesanan ini dibatalkan oleh pelanggan sebelum dikonfirmasi.";
    default:
      return "Tidak ada aksi yang tersedia untuk status ini.";
  }
}

/**
 * Sub-order status → pill emphasis (screen 1). The pill carries the *work* the
 * order needs: red while money is owed, amber while the kitchen has it, green
 * once it is ready to serve, and quiet once it is done.
 */
function statusPillTone(order: OrderStatusView): PillTone {
  if (order.status === "REJECTED" || order.status === "CANCELLED") {
    return "error";
  }
  if (isUnpaid(order)) return "error";

  switch (order.status) {
    case "PENDING_CONFIRMATION":
    case "CONFIRMED":
    case "PREPARING":
      return "warning";
    case "READY":
      return "success";
    default:
      return "neutral";
  }
}

/**
 * Sub-order status → table-badge tint (screen 1). The badge anchors the card,
 * so it tints with the same story the pill tells.
 */
function orderBadgeClass(order: OrderStatusView): string {
  if (order.status === "REJECTED" || order.status === "CANCELLED") {
    return "bg-error-container text-on-error-container";
  }
  if (isUnpaid(order)) return "bg-primary text-primary-foreground";

  switch (order.status) {
    case "READY":
      return "bg-secondary-container text-on-secondary-container";
    case "PENDING_CONFIRMATION":
    case "CONFIRMED":
    case "PREPARING":
      return "bg-tertiary-container text-on-tertiary-container";
    default:
      return "bg-muted text-muted-foreground";
  }
}

/**
 * The card's status sub-line (screen 1): a plain sentence for what happens
 * next, so the pill's label never has to carry the nuance alone.
 */
function orderStatusDetail(order: OrderStatusView): string {
  switch (order.status) {
    case "PENDING_CONFIRMATION":
      return awaitingQrisPayment(order)
        ? "Menunggu pembayaran QRIS"
        : "Menunggu pembayaran";
    case "CONFIRMED":
    case "PREPARING":
      return isUnpaid(order) ? "Sedang dimasak dapur" : "Lunas · Di dapur";
    case "READY":
      return "Siap diantar ke meja";
    case "COMPLETED":
      return "Pesanan selesai";
    case "REJECTED":
      return "Ditolak";
    case "CANCELLED":
      return "Dibatalkan";
  }
}

/**
 * The card's status pill (screen 1): the board's operational vocabulary rather
 * than the raw lifecycle label, so a card, its tab and the cashier strip all
 * name the same state the same way.
 */
function cardStatusLabel(order: OrderStatusView): string {
  if (order.status === "REJECTED") return "Ditolak";
  if (order.status === "CANCELLED") return "Dibatalkan";
  if (isUnpaid(order)) return "Bayar Kasir";

  switch (order.status) {
    case "READY":
      return "Siap Saji";
    case "COMPLETED":
      return "Selesai";
    case "PENDING_CONFIRMATION":
      return "Menunggu konfirmasi";
    default:
      return "Diproses";
  }
}

function EmptyState({
  icon: Icon,
  title,
  description,
}: {
  icon: typeof ClipboardList;
  title: string;
  description: string;
}) {
  return (
    <div className="flex flex-col items-center justify-center gap-gutter-sm rounded-md bg-card p-gutter-xl text-center shadow-sm">
      <span className="flex size-11 items-center justify-center rounded-full bg-background text-muted-foreground">
        <Icon className="size-5" aria-hidden />
      </span>
      <p className="text-title-md text-foreground">{title}</p>
      <p className="text-body-sm text-muted-foreground">{description}</p>
    </div>
  );
}

function ListSkeleton() {
  return (
    /* Same column rhythm as the board, so the cards do not jump when they land. */
    <div className="columns-1 gap-gutter-lg md:columns-2 xl:columns-3">
      {[0, 1, 2, 3, 4, 5].map((key) => (
        <Skeleton
          key={key}
          className="mb-gutter-lg h-72 w-full break-inside-avoid rounded-xl"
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
    <section className="flex flex-col gap-gutter-sm">
      <h2 className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase">
        {title}
      </h2>
      <p className="rounded-md bg-card p-gutter-lg text-body-md text-muted-foreground shadow-sm">
        {children}
      </p>
    </section>
  );
}

function NoTenantState() {
  return (
    <NoticeState title="Tidak ada tenant aktif">
      <span className="flex items-center gap-gutter-sm">
        <UtensilsCrossed className="size-4" aria-hidden />
        Pilih tenant aktif terlebih dahulu untuk mengelola pesanan.
      </span>
    </NoticeState>
  );
}
