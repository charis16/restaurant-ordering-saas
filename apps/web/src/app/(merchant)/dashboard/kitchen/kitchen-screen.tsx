"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  BellRing,
  Check,
  CheckCircle2,
  ChefHat,
  Clock,
  LoaderCircle,
  RefreshCw,
  Store,
  UtensilsCrossed,
  Volume2,
  VolumeX,
  type LucideIcon,
} from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { Pill, type PillTone } from "@/components/dashboard/pill";
import { ConfirmDialog } from "@/components/platform/modal";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import {
  completeKitchenPreparation,
  fetchKitchenTickets,
  fetchOutlets,
  markKitchenItemPrepared,
  subscribeMerchantPush,
} from "@/lib/api/merchant";
import {
  SUB_ORDER_STATUS_LABELS,
  type KitchenTicket,
  type MerchantOrderItem,
  type MerchantSubOrderDetail,
  type Outlet,
  type SubOrderStatus,
} from "@/lib/api/types";
import { formatDateTime } from "@/lib/format";
import { usePushNotifications } from "@/lib/push";
import { cn } from "@/lib/utils";

/**
 * Kitchen board (Dapur, Phase 5H). A dedicated view for kitchen staff: the
 * outlet's active sub-orders oldest-first, with per-line preparation ticking and
 * a whole-ticket "Selesai Disiapkan" action. The API owns every rule — it is the
 * only authority on scope (NOT_FOUND out of scope) and lifecycle (CONFLICT on an
 * illegal transition), so this board never trusts its own state to gate an
 * action (ADR-028/ADR-040).
 *
 * It reuses the existing order services and the STAFF-held `order:view` /
 * `order:manage` permissions; it adds no new auth or routing.
 */

/** Queue refresh cadence (spec: ~5 seconds). Push (ADR-045) also refreshes. */
const POLL_INTERVAL_MS = 5_000;

/** Waiting-time thresholds that tint the elapsed indicator. */
const WAITING_WARN_MINUTES = 10;
const WAITING_LATE_MINUTES = 20;

function messageOf(cause: unknown, fallback: string): string {
  return cause instanceof ApiError ? cause.message : fallback;
}

/**
 * Chip emphasis follows the redesign: a ticket already being cooked reads as
 * the tonal default, one merely confirmed stays neutral until work starts.
 */
function statusPillTone(status: SubOrderStatus): PillTone {
  return status === "CONFIRMED" ? "neutral" : "tonal";
}

/** The board's status filter. The queue only ever holds these two statuses. */
type QueueFilter = "all" | "CONFIRMED" | "PREPARING";

const QUEUE_FILTERS: { key: QueueFilter; label: string }[] = [
  { key: "all", label: "Semua" },
  { key: "CONFIRMED", label: SUB_ORDER_STATUS_LABELS.CONFIRMED },
  { key: "PREPARING", label: SUB_ORDER_STATUS_LABELS.PREPARING },
];

/** Zero-padded queue position, "#01": the board numbers tickets oldest first. */
function queueLabel(position: number): string {
  return `#${String(position).padStart(2, "0")}`;
}

/** The public code the guest shows the cashier. Always set on a sub-order. */
function ticketReference(ticket: KitchenTicket): string {
  return ticket.orderReference || ticket.subOrderNumber;
}

/** "Table 03 · ORD-S6HZN48J", or just the reference when nothing is served. */
function ticketLabel(ticket: KitchenTicket): string {
  return ticket.servingTableName
    ? `${ticket.servingTableName} · ${ticketReference(ticket)}`
    : ticketReference(ticket);
}

/** "Baru saja", "12 mnt", or "1 j 05 mnt" — elapsed since the order was placed. */
function formatElapsed(fromIso: string, now: number): string {
  const started = new Date(fromIso).getTime();
  if (Number.isNaN(started)) return "—";
  const minutes = Math.max(0, Math.floor((now - started) / 60_000));
  if (minutes < 1) return "Baru saja";
  if (minutes < 60) return `${minutes} mnt`;
  return `${Math.floor(minutes / 60)} j ${String(minutes % 60).padStart(2, "0")} mnt`;
}

/** Tints the elapsed indicator so a long-waiting ticket stands out. */
function elapsedClassName(minutes: number): string {
  if (minutes >= WAITING_LATE_MINUTES) return "text-destructive";
  if (minutes >= WAITING_WARN_MINUTES) return "text-warning";
  return "text-muted-foreground";
}

function elapsedMinutes(fromIso: string, now: number): number {
  const started = new Date(fromIso).getTime();
  return Number.isNaN(started)
    ? 0
    : Math.max(0, Math.floor((now - started) / 60_000));
}

/**
 * A short, dependency-free two-tone chime for a newly arrived ticket. The audio
 * context is created lazily on the enabling click (a user gesture), which is
 * what browsers require before audio may play.
 */
let audioContext: AudioContext | null = null;

async function primeAudio(): Promise<void> {
  try {
    if (!audioContext) {
      const Ctor =
        window.AudioContext ??
        (window as unknown as { webkitAudioContext?: typeof AudioContext })
          .webkitAudioContext;
      if (!Ctor) return;
      audioContext = new Ctor();
    }
    // resume() resolves asynchronously; awaiting it before scheduling tones is
    // what makes the first chime audible under the browser autoplay policy (the
    // click that enables sound is the user gesture it requires).
    if (audioContext.state === "suspended") {
      await audioContext.resume();
    }
  } catch {
    audioContext = null;
  }
}

function playChime(): void {
  const ctx = audioContext;
  if (!ctx) return;
  try {
    const now = ctx.currentTime;
    for (const [index, frequency] of [880, 1320].entries()) {
      const oscillator = ctx.createOscillator();
      const gain = ctx.createGain();
      const start = now + index * 0.16;
      oscillator.type = "sine";
      oscillator.frequency.value = frequency;
      gain.gain.setValueAtTime(0.0001, start);
      gain.gain.exponentialRampToValueAtTime(0.2, start + 0.02);
      gain.gain.exponentialRampToValueAtTime(0.0001, start + 0.24);
      oscillator.connect(gain).connect(ctx.destination);
      oscillator.start(start);
      oscillator.stop(start + 0.26);
    }
  } catch {
    /* Audio is best-effort; never let it break the board. */
  }
}

/**
 * The sound toggle is a device preference, not board state: it lives in
 * localStorage so navigating to another section and back — which unmounts the
 * board — does not silently mute the kitchen again.
 */
const SOUND_PREFERENCE_KEY = "kds.sound";

function readSoundPreference(): boolean {
  try {
    return window.localStorage.getItem(SOUND_PREFERENCE_KEY) === "on";
  } catch {
    return false;
  }
}

function writeSoundPreference(on: boolean): void {
  try {
    if (on) window.localStorage.setItem(SOUND_PREFERENCE_KEY, "on");
    else window.localStorage.removeItem(SOUND_PREFERENCE_KEY);
  } catch {
    // Storage can be unavailable (private mode, blocked cookies).
  }
}

export default function KitchenScreen() {
  const { activeTenantId, membership, can } = useSession();
  const canView = can("order:view");
  const canManage = can("order:manage");
  const toast = useToast();

  const [outlets, setOutlets] = useState<Outlet[] | null>(null);
  const [outletId, setOutletId] = useState<string | null>(null);
  const [reloadToken, setReloadToken] = useState(0);
  const [listError, setListError] = useState<string | null>(null);
  // Tagged by scope so switching outlet shows the loading state, not the
  // previous outlet's queue.
  const [queue, setQueue] = useState<{
    key: string;
    rows: KitchenTicket[];
    /** When this queue was fetched; drives the elapsed indicators. */
    fetchedAt: number;
  } | null>(null);

  /** Board-level action in flight: a single item id or a whole ticket id. */
  const [busyItemId, setBusyItemId] = useState<string | null>(null);
  const [busyTicketId, setBusyTicketId] = useState<string | null>(null);
  /** The ticket awaiting confirmation because items remain unprepared. */
  const [confirmTicket, setConfirmTicket] = useState<KitchenTicket | null>(
    null,
  );
  const [soundOn, setSoundOn] = useState(readSoundPreference);
  const [statusFilter, setStatusFilter] = useState<QueueFilter>("all");

  const key = `${activeTenantId ?? ""}|${outletId ?? ""}`;
  // The board shows only work the kitchen can start: a ticket appears once the
  // merchant has confirmed it and leaves the board once it is marked ready. (The
  // API still returns all active sub-orders; the board owns this display choice,
  // so the chime below fires only on a ticket that just became visible.)
  const tickets = useMemo(() => {
    if (queue?.key !== key) return null;
    return queue.rows.filter(
      (ticket) =>
        ticket.status === "CONFIRMED" || ticket.status === "PREPARING",
    );
  }, [queue, key]);

  /**
   * The board's tickets, numbered by arrival (the API returns oldest first) and
   * narrowed to the status filter. The number is the ticket's place in the
   * queue rather than in the visible list, so filtering never renumbers a card.
   */
  const numberedTickets = useMemo(() => {
    if (!tickets) return null;
    const numbered = tickets.map((ticket, index) => ({
      ticket,
      position: index + 1,
    }));
    return statusFilter === "all"
      ? numbered
      : numbered.filter(({ ticket }) => ticket.status === statusFilter);
  }, [tickets, statusFilter]);

  /** Head of the queue, and how much of it is already on the stove. */
  const nextTicket = tickets?.[0] ?? null;
  const queueSize = tickets?.length ?? 0;
  const preparingCount =
    tickets?.filter((ticket) => ticket.status === "PREPARING").length ?? 0;
  /** Tells the two empty states apart: an empty filter, or an empty service. */
  const hasQueue = queueSize > 0;

  const now = queue?.key === key ? queue.fetchedAt : 0;
  const initialLoading = tickets === null && listError === null;

  const refresh = useCallback(() => setReloadToken((token) => token + 1), []);

  function toggleSound() {
    const next = !soundOn;
    setSoundOn(next);
    writeSoundPreference(next);
    // Enabling rings the chime once: it proves the audio path works, and the
    // click is the user gesture browsers require before later chimes may play.
    if (next) void primeAudio().then(playChime);
  }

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

  // Load the selected outlet's active kitchen queue.
  useEffect(() => {
    if (!activeTenantId || !canView || !outletId) return;

    let cancelled = false;
    const scopeKey = key;

    void (async () => {
      try {
        const rows = await fetchKitchenTickets(outletId);
        if (cancelled) return;
        setQueue({ key: scopeKey, rows, fetchedAt: Date.now() });
        setListError(null);
      } catch (cause) {
        if (cancelled) return;
        setQueue((current) =>
          current && current.key === scopeKey
            ? current
            : { key: scopeKey, rows: [], fetchedAt: Date.now() },
        );
        setListError(messageOf(cause, "Antrean dapur tidak dapat dimuat."));
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [activeTenantId, canView, outletId, key, reloadToken]);

  // Keep the queue live: poll on the spec's cadence for as long as the board is
  // open, so new orders appear and elapsed times stay fresh without a tap.
  useEffect(() => {
    if (!activeTenantId || !canView || !outletId) return;
    const timer = window.setInterval(refresh, POLL_INTERVAL_MS);
    return () => window.clearInterval(timer);
  }, [activeTenantId, canView, outletId, refresh]);

  // Web Push (ADR-045): the same device-level subscription the order screens
  // use, so a merchant confirmation can land here immediately.
  const push = usePushNotifications({
    subscribe: subscribeMerchantPush,
    onRefresh: refresh,
    syncKey: activeTenantId ?? "",
  });

  useEffect(() => {
    if (push.error) toast.error(push.error);
  }, [push.error, toast]);

  // Chime once per newly arrived ticket. The first load (and any outlet switch)
  // seeds the baseline without ringing, so existing orders stay silent.
  const seen = useRef<{ key: string; ids: Set<string> }>({
    key: "",
    ids: new Set(),
  });
  useEffect(() => {
    if (!tickets) return;
    const isSameScope = seen.current.key === key;
    const known = seen.current.ids;
    const hasNew =
      isSameScope && tickets.some((ticket) => !known.has(ticket.id));
    if (soundOn && hasNew) void primeAudio().then(playChime);
    seen.current = { key, ids: new Set(tickets.map((ticket) => ticket.id)) };
  }, [tickets, key, soundOn]);

  /** Replaces one ticket in place after an action returns the updated detail. */
  const applyDetail = useCallback(
    (updated: MerchantSubOrderDetail) => {
      setQueue((current) =>
        current && current.key === key
          ? {
              ...current,
              rows: current.rows.map((ticket) =>
                ticket.id === updated.id ? { ...ticket, ...updated } : ticket,
              ),
            }
          : current,
      );
    },
    [key],
  );

  async function markItem(ticket: KitchenTicket, item: MerchantOrderItem) {
    setBusyItemId(item.id);
    try {
      applyDetail(await markKitchenItemPrepared(ticket.id, item.id));
    } catch (cause) {
      toast.error(messageOf(cause, "Item tidak dapat ditandai siap."));
      refresh();
    } finally {
      setBusyItemId(null);
    }
  }

  async function completeTicket(ticket: KitchenTicket) {
    setConfirmTicket(null);
    setBusyTicketId(ticket.id);
    try {
      applyDetail(await completeKitchenPreparation(ticket.id));
      toast.success("Pesanan ditandai siap disajikan.");
    } catch (cause) {
      toast.error(messageOf(cause, "Pesanan tidak dapat ditandai siap."));
      refresh();
    } finally {
      setBusyTicketId(null);
    }
  }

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
        className="flex flex-col gap-gutter-md sm:flex-row sm:items-end sm:justify-between"
      >
        <div className="flex flex-col gap-gutter-xs">
          <h1 className="text-display-lg-mobile text-balance text-foreground lg:text-display-lg">
            Dapur
          </h1>
          <p className="text-body-md text-pretty text-muted-foreground">
            Urutan antrean otomatis dari pesanan paling awal (#01). Tandai tiap
            item, lalu selesaikan pesanan.
          </p>
        </div>

        {outlets && outlets.length > 0 ? (
          <div className="flex flex-wrap items-center gap-gutter-sm">
            {outlets.length > 1 ? (
              <Select
                aria-label="Outlet"
                value={outletId ?? ""}
                onChange={(event) => setOutletId(event.target.value)}
                className="w-full sm:w-48"
                selectClassName="h-11 rounded-full bg-card pr-9 text-label-md shadow-sm"
              >
                {outlets.map((outlet) => (
                  <option key={outlet.id} value={outlet.id}>
                    {outlet.name}
                  </option>
                ))}
              </Select>
            ) : null}

            <button
              type="button"
              aria-pressed={soundOn}
              onClick={toggleSound}
              className={cn(
                "inline-flex min-h-11 items-center gap-gutter-sm rounded-full px-gutter-md text-label-md transition-colors ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70",
                soundOn
                  ? "bg-primary text-primary-foreground"
                  : "bg-card text-foreground shadow-sm hover:bg-muted/60",
              )}
            >
              {soundOn ? (
                <Volume2 className="size-4" aria-hidden />
              ) : (
                <VolumeX className="size-4" aria-hidden />
              )}
              {soundOn ? "Suara aktif" : "Suara nonaktif"}
            </button>

            <Button
              type="button"
              variant="ghost"
              onClick={refresh}
              className="min-h-11 rounded-full bg-card px-gutter-lg text-label-lg text-foreground shadow-sm hover:bg-muted"
            >
              <RefreshCw aria-hidden />
              Muat ulang
            </Button>
          </div>
        ) : null}
      </section>

      {push.state === "prompt" || push.state === "busy" ? (
        <Alert className="bg-card">
          <BellRing aria-hidden />
          <AlertTitle>Aktifkan notifikasi pesanan baru</AlertTitle>
          <AlertDescription className="flex flex-col items-start gap-gutter-sm">
            <span>
              Pesanan baru akan muncul otomatis tanpa menyegarkan halaman saat
              izin notifikasi diberikan.
            </span>
            <Button
              type="button"
              disabled={push.state === "busy"}
              onClick={() => void push.requestPermission()}
              className="min-h-11 rounded-full px-gutter-lg text-label-lg"
            >
              Izinkan notifikasi
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}

      {outlets && outlets.length === 0 ? (
        <EmptyState
          icon={Store}
          title="Belum ada outlet"
          description="Tambahkan outlet untuk mulai menerima pesanan."
        />
      ) : null}

      {listError ? (
        <Alert variant="destructive">
          <AlertTitle>Antrean gagal dimuat</AlertTitle>
          <AlertDescription className="flex flex-col items-start gap-3">
            <span>{listError}</span>
            <Button variant="outline" size="sm" onClick={refresh}>
              <RefreshCw aria-hidden />
              Coba lagi
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}

      {initialLoading && outletId ? <BoardSkeleton /> : null}

      {hasQueue && nextTicket ? (
        <section
          aria-label="Ringkasan Antrean Dapur"
          className="flex flex-col justify-between gap-gutter-md rounded-xl border border-border/20 bg-card p-gutter-md shadow-sm lg:flex-row lg:items-center"
        >
          <div className="flex flex-wrap items-center gap-gutter-md">
            <div className="flex items-center gap-gutter-sm">
              <span className="rounded-lg bg-primary-container px-gutter-sm py-1 text-label-md text-primary tabular-nums">
                {queueLabel(1)}
              </span>
              <div className="flex min-w-0 flex-col">
                <span className="text-label-sm text-muted-foreground">
                  Antrean Berikutnya
                </span>
                <span className="truncate text-title-md text-foreground">
                  {ticketLabel(nextTicket)}
                </span>
              </div>
            </div>

            <div className="hidden h-8 w-px bg-border/40 sm:block" />

            <div className="flex items-center gap-gutter-sm">
              <Pill tone="neutral">{queueSize} antrean aktif</Pill>
              <Pill tone="tonal">{preparingCount} sedang disiapkan</Pill>
            </div>
          </div>

          <div
            role="group"
            aria-label="Filter status"
            className="no-scrollbar flex items-center gap-gutter-xs overflow-x-auto"
          >
            {QUEUE_FILTERS.map((filter) => (
              <button
                key={filter.key}
                type="button"
                aria-pressed={statusFilter === filter.key}
                onClick={() => setStatusFilter(filter.key)}
                className={cn(
                  "inline-flex min-h-9 shrink-0 items-center rounded-full px-gutter-md text-label-sm transition-colors ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70",
                  statusFilter === filter.key
                    ? "bg-secondary text-primary"
                    : "bg-surface-container-low text-foreground hover:bg-muted/60",
                )}
              >
                {filter.label}
              </button>
            ))}
          </div>
        </section>
      ) : null}

      {numberedTickets === null ? null : numberedTickets.length > 0 ? (
        /* Columns, not a row grid: tickets differ in height by how many lines
           they carry, so a bento board keeps the queue packed instead of
           leaving the shorter ticket's space empty under each row. */
        <ul className="columns-1 gap-gutter-lg md:columns-2 xl:columns-3">
          {numberedTickets.map(({ ticket, position }) => (
            <li key={ticket.id} className="mb-gutter-lg break-inside-avoid">
              <TicketCard
                ticket={ticket}
                position={position}
                next={position === 1}
                now={now}
                canManage={canManage}
                busyItemId={busyItemId}
                busyTicketId={busyTicketId}
                onMarkItem={(item) => void markItem(ticket, item)}
                onComplete={() => setConfirmTicket(ticket)}
              />
            </li>
          ))}
        </ul>
      ) : listError ? null : (
        // A failed load keeps the alert above as the only message: an empty
        // board would wrongly read as "no orders".
        <EmptyState
          icon={hasQueue ? CheckCircle2 : ChefHat}
          title={
            hasQueue
              ? "Tidak ada antrean di filter ini"
              : "Tidak ada pesanan aktif"
          }
          description={
            hasQueue
              ? "Pesanan pada status yang dipilih sudah tidak ada di dapur."
              : "Pesanan yang perlu disiapkan akan muncul di sini secara otomatis."
          }
        />
      )}

      <ConfirmDialog
        open={confirmTicket !== null}
        title="Tandai semua item siap?"
        message={
          confirmTicket
            ? `Masih ada ${unpreparedCount(confirmTicket)} item yang belum ditandai siap. Tandai semuanya dan kirim pesanan ini sebagai siap disajikan?`
            : ""
        }
        confirmLabel="Ya, tandai semua"
        pending={busyTicketId !== null}
        onConfirm={() => confirmTicket && void completeTicket(confirmTicket)}
        onCancel={() => setConfirmTicket(null)}
      />
    </>
  );
}

function unpreparedCount(ticket: KitchenTicket): number {
  return ticket.items.filter((item) => !item.prepared).length;
}

function TicketCard({
  ticket,
  position,
  next,
  now,
  canManage,
  busyItemId,
  busyTicketId,
  onMarkItem,
  onComplete,
}: {
  ticket: KitchenTicket;
  /** Place in the queue, oldest first; drives the "#01" badge. */
  position: number;
  /** Whether this is the head of the queue, which the board emphasises. */
  next: boolean;
  now: number;
  canManage: boolean;
  busyItemId: string | null;
  busyTicketId: string | null;
  onMarkItem: (item: MerchantOrderItem) => void;
  onComplete: () => void;
}) {
  const total = ticket.items.length;
  const prepared = total - unpreparedCount(ticket);
  const percent = total > 0 ? Math.round((prepared / total) * 100) : 0;
  const allPrepared = total > 0 && prepared === total;
  const minutes = elapsedMinutes(ticket.createdAt, now);
  const reference = ticketReference(ticket);
  const table = ticket.servingTableName?.trim() || null;
  const ticketBusy = busyTicketId === ticket.id;

  return (
    <article
      className={cn(
        "flex flex-col gap-gutter-md rounded-xl border bg-card p-gutter-lg shadow-sm",
        // The ticket at the head of the queue carries the emphasis, so the
        // kitchen sees at a glance what to start next.
        next ? "border-primary/50 ring-1 ring-primary/20" : "border-border/20",
      )}
    >
      <div className="flex flex-col gap-gutter-sm">
        <div className="flex items-start justify-between gap-gutter-sm">
          <div className="flex min-w-0 items-center gap-gutter-sm">
            <span
              className={cn(
                "grid size-11 shrink-0 place-items-center rounded-xl text-label-lg tabular-nums",
                next
                  ? "bg-primary text-primary-foreground"
                  : "bg-secondary text-primary",
              )}
            >
              {queueLabel(position)}
            </span>
            <div className="flex min-w-0 flex-col">
              <div className="flex items-center gap-gutter-xs">
                <span className="truncate text-title-md text-foreground">
                  {table ?? reference}
                </span>
                {next ? (
                  <span className="shrink-0 rounded-full bg-primary-container px-gutter-xs py-0.5 text-label-sm text-on-primary-container">
                    Prioritas
                  </span>
                ) : null}
              </div>
              {/* The reference repeats the title only when a table names it. */}
              {table ? (
                <span className="truncate text-body-sm text-muted-foreground">
                  {reference}
                </span>
              ) : null}
            </div>
          </div>

          <Pill tone={statusPillTone(ticket.status)}>
            {SUB_ORDER_STATUS_LABELS[ticket.status]}
          </Pill>
        </div>

        <div className="flex items-center justify-between gap-gutter-sm text-body-sm text-muted-foreground tabular-nums">
          <span>{formatDateTime(ticket.createdAt)}</span>
          <span
            className={cn(
              "inline-flex items-center gap-gutter-xs text-label-sm",
              elapsedClassName(minutes),
            )}
          >
            <Clock className="size-3.5" aria-hidden />
            {formatElapsed(ticket.createdAt, now)}
          </span>
        </div>
      </div>

      {ticket.note ? (
        <p className="rounded-lg bg-background px-gutter-md py-gutter-sm text-body-sm text-foreground">
          <span className="text-label-md">Catatan: </span>
          {ticket.note}
        </p>
      ) : null}

      <div className="flex flex-col divide-y divide-border/40 border-t border-border/40 pt-gutter-xs">
        {ticket.items.map((item) => (
          <KitchenItemRow
            key={item.id}
            item={item}
            canManage={canManage}
            busy={busyItemId === item.id}
            disabled={item.prepared || busyItemId === item.id || ticketBusy}
            onMarkPrepared={() => onMarkItem(item)}
          />
        ))}
      </div>

      <div className="flex flex-col gap-gutter-sm">
        <div className="flex flex-col gap-gutter-xs">
          <div className="flex items-center justify-between text-body-sm text-muted-foreground tabular-nums">
            <span>
              {prepared}/{total} item disiapkan
            </span>
            <span>{percent}%</span>
          </div>
          <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
            <div
              className={cn(
                "h-full rounded-full transition-all duration-300 ease-state-change",
                allPrepared ? "bg-success" : "bg-primary",
              )}
              style={{ width: `${percent}%` }}
            />
          </div>
        </div>

        {canManage ? (
          <Button
            type="button"
            disabled={ticketBusy || busyItemId !== null}
            onClick={onComplete}
            className={cn(
              "min-h-11 w-full rounded-full px-gutter-lg text-label-lg",
              // The action takes the full emphasis only once every line is
              // ticked; until then it stays a secondary, tonal button.
              !allPrepared && "bg-secondary text-primary hover:bg-secondary/80",
            )}
          >
            {ticketBusy ? (
              <LoaderCircle className="animate-spin" aria-hidden />
            ) : (
              <CheckCircle2 aria-hidden />
            )}
            Selesai Disiapkan
          </Button>
        ) : null}
      </div>
    </article>
  );
}

/**
 * One order line. The whole row is the target, not just the tick — a cook taps
 * the dish, not a 28px circle. Read-only callers get the same row without the
 * control, so the layout never shifts with the caller's permissions.
 */
function KitchenItemRow({
  item,
  canManage,
  busy,
  disabled,
  onMarkPrepared,
}: {
  item: MerchantOrderItem;
  canManage: boolean;
  busy: boolean;
  disabled: boolean;
  onMarkPrepared: () => void;
}) {
  const options = item.options
    .map((option) => option.optionName)
    .filter(Boolean)
    .join(", ");

  const row = (
    <>
      <span className="flex min-w-0 flex-col">
        <span
          className={cn(
            "text-title-md",
            item.prepared
              ? "text-muted-foreground line-through"
              : "text-foreground",
          )}
        >
          {item.quantity}x {item.name}
        </span>
        {options ? (
          <span className="truncate text-body-sm text-muted-foreground">
            {options}
          </span>
        ) : null}
        {item.notes ? (
          <span className="truncate text-body-sm text-muted-foreground">
            Catatan: {item.notes}
          </span>
        ) : null}
      </span>

      <span
        className={cn(
          "grid size-7 shrink-0 place-items-center rounded-full",
          item.prepared
            ? "bg-success text-on-success"
            : "border border-border text-muted-foreground",
        )}
      >
        {busy ? (
          <LoaderCircle className="size-3.5 animate-spin" aria-hidden />
        ) : (
          <Check className="size-3.5" aria-hidden />
        )}
      </span>
    </>
  );

  if (!canManage) {
    return (
      <div className="flex w-full items-center justify-between gap-gutter-sm px-gutter-xs py-gutter-sm">
        {row}
      </div>
    );
  }

  return (
    <button
      type="button"
      aria-pressed={item.prepared}
      aria-label={
        item.prepared ? `${item.name} sudah siap` : `Tandai ${item.name} siap`
      }
      title={item.prepared ? "Sudah siap" : "Tandai siap"}
      disabled={disabled}
      onClick={onMarkPrepared}
      className={cn(
        // `hover:opacity-100` opts this row out of the global button hover-dim:
        // the row is a large surface, so a background tint is the feedback that
        // reads here, not the whole line fading.
        "flex w-full items-center justify-between gap-gutter-sm rounded-lg px-gutter-xs py-gutter-sm text-left transition-colors ease-state-change outline-none hover:opacity-100 focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:active:opacity-100",
        !item.prepared && "hover:bg-muted/60",
      )}
    >
      {row}
    </button>
  );
}

function EmptyState({
  icon: Icon,
  title,
  description,
}: {
  icon: LucideIcon;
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

function BoardSkeleton() {
  return (
    /* Same column rhythm as the board, so the tickets do not jump when they land. */
    <div className="columns-1 gap-gutter-lg md:columns-2 xl:columns-3">
      <Skeleton className="mb-gutter-lg h-64 w-full break-inside-avoid rounded-xl" />
      <Skeleton className="mb-gutter-lg h-64 w-full break-inside-avoid rounded-xl" />
      <Skeleton className="mb-gutter-lg h-64 w-full break-inside-avoid rounded-xl" />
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
        Pilih tenant aktif terlebih dahulu untuk membuka dapur.
      </span>
    </NoticeState>
  );
}
