"use client";

import { useEffect, useCallback, useState } from "react";
import Link from "next/link";
import {
  Bell,
  BellRing,
  ChevronLeft,
  Clock,
  LoaderCircle,
  Mail,
  MapPin,
  PackageCheck,
  Phone,
  RefreshCw,
  Store,
  TriangleAlert,
  User,
  UtensilsCrossed,
} from "lucide-react";

import { GuestNavBar, GuestShell } from "@/components/menu/guest-shell";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button, buttonVariants } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import {
  cancelGuestSubOrder,
  fetchGuestOrder,
  subscribeGuestPush,
} from "@/lib/api/public";
import type {
  GuestOrder,
  GuestSubOrder,
  OrderStatus,
  PaymentStatus,
  SubOrderStatus,
} from "@/lib/api/types";
import {
  guestPayment,
  ORDER_STATUS_LABELS,
  PAYMENT_STATUS_LABELS,
  SUB_ORDER_STATUS_LABELS,
} from "@/lib/api/types";
import { formatCurrency } from "@/lib/format";
import { usePushNotifications, type PushNotifications } from "@/lib/push";
import { cn } from "@/lib/utils";

/**
 * The customer's order screen (Phase 5C/5D). It reads the parent order by its
 * opaque public token and shows the derived aggregate status plus one row per
 * restaurant (sub-order). Because the status is derived server-side and the
 * order keeps its own lifecycle, the screen is reloadable and always reflects
 * the restaurants' current progress; it also polls while an order is still open
 * so a merchant's confirmation or progress shows up without a manual refresh
 * (ADR-040). A device that does not own the order (a different participant)
 * gets NOT_FOUND, so the token is never guessable (ADR-030).
 */

type Load =
  | { status: "loading" }
  | { status: "not-found" }
  | { status: "expired" }
  | { status: "error"; message: string }
  | { status: "ready"; order: GuestOrder };

type Props = {
  participantToken: string;
  /** The opaque public order token returned once by checkout (ADR-021). */
  orderToken: string;
  /** Back to the unified menu for this location. */
  menuHref: string;
};

export function GuestOrderScreen({
  participantToken,
  orderToken,
  menuHref,
}: Props) {
  const [load, setLoad] = useState<Load>({ status: "loading" });
  const [reloadToken, setReloadToken] = useState(0);
  const [refreshing, setRefreshing] = useState(false);

  useEffect(() => {
    let cancelled = false;

    void (async () => {
      try {
        const order = await fetchGuestOrder(participantToken, orderToken);
        if (!cancelled) setLoad({ status: "ready", order });
      } catch (cause) {
        if (cancelled) return;
        if (cause instanceof ApiError && cause.code === "NOT_FOUND") {
          setLoad({ status: "not-found" });
        } else if (cause instanceof ApiError && cause.code === "UNAUTHORIZED") {
          setLoad({ status: "expired" });
        } else {
          setLoad({
            status: "error",
            message:
              cause instanceof ApiError
                ? cause.message
                : "Pesanan tidak dapat dimuat.",
          });
        }
      } finally {
        if (!cancelled) setRefreshing(false);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [participantToken, orderToken, reloadToken]);

  /** Refetches the status without dropping the current view to a skeleton. */
  const refresh = useCallback(() => {
    setRefreshing(true);
    setReloadToken((value) => value + 1);
  }, []);

  // Web Push (ADR-045): this device subscribes to status pushes for this order,
  // and the screen refetches on a push or when it regains focus, so a
  // merchant's confirmation appears without a manual reload. Scoped to the
  // order token, so tracking a different order re-points the subscription.
  // There is no on/off control — the prompt only asks for permission once.
  const push = usePushNotifications({
    subscribe: (subscription) =>
      subscribeGuestPush(participantToken, orderToken, subscription),
    onRefresh: refresh,
    syncKey: orderToken,
  });

  const order = load.status === "ready" ? load.order : null;
  const isOpen = order !== null && !isTerminalStatus(order.status);
  // The collection the customer acted on: an online QRIS payment when one
  // exists (its state is separate from the cash lifecycle), else the cashier
  // row (ADR-043/ADR-047).
  const payment = order ? guestPayment(order) : null;

  // Poll while the order is still open so merchant-driven changes (confirm,
  // preparing, ready, complete) appear without a tap. Polling stops on any
  // terminal status and on unmount.
  useEffect(() => {
    if (!isOpen) return;

    const timer = window.setInterval(() => {
      setRefreshing(true);
      setReloadToken((value) => value + 1);
    }, POLL_INTERVAL_MS);

    return () => window.clearInterval(timer);
  }, [isOpen, reloadToken]);

  /** Replaces the view with the server's response after a cancellation. */
  const handleCancelled = (updated: GuestOrder) => {
    setLoad({ status: "ready", order: updated });
  };

  return (
    <GuestShell
      nav={
        <GuestNavBar
          backHref={menuHref}
          title="Pesanan"
          trailing={
            order ? (
              <button
                type="button"
                aria-label="Muat ulang status"
                disabled={refreshing}
                onClick={refresh}
                className="inline-flex size-9 items-center justify-center rounded-full text-primary transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-60 disabled:opacity-50"
              >
                <RefreshCw
                  className={cn("size-5", refreshing && "animate-spin")}
                  aria-hidden
                />
              </button>
            ) : null
          }
        />
      }
    >
      <section
        aria-label="Informasi Pesanan"
        className="flex flex-col gap-gutter-xs"
      >
        <h1 className="text-display-lg-mobile text-balance text-foreground">
          Pesanan
        </h1>
        <p className="text-body-md text-muted-foreground">
          {order ? order.orderReference : "Memuat…"}
        </p>
      </section>

      {order ? <GuestNotificationsPrompt push={push} /> : null}

      {load.status === "loading" ? (
        <div className="flex flex-col gap-section">
          <Skeleton className="h-32 w-full rounded-md" />
          <Skeleton className="h-44 w-full rounded-md" />
        </div>
      ) : null}

      {load.status === "not-found" ? (
        <Card>
          <CardHeader>
            <span className="flex size-9 items-center justify-center rounded-full bg-destructive/10 text-destructive">
              <TriangleAlert className="size-4.5" aria-hidden />
            </span>
            <CardTitle>Pesanan tidak ditemukan</CardTitle>
            <CardDescription>
              Tautan pesanan ini tidak berlaku di perangkat ini. Pastikan Anda
              membukanya dari perangkat yang sama saat memesan.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Link
              href={menuHref}
              className={cn(buttonVariants({ variant: "outline", size: "sm" }))}
            >
              <ChevronLeft aria-hidden />
              Kembali ke menu
            </Link>
          </CardContent>
        </Card>
      ) : null}

      {load.status === "expired" ? (
        <Card>
          <CardHeader>
            <span className="flex size-9 items-center justify-center rounded-full bg-destructive/10 text-destructive">
              <TriangleAlert className="size-4.5" aria-hidden />
            </span>
            <CardTitle>Sesi telah berakhir</CardTitle>
            <CardDescription>
              Sesi lokasi ini sudah berakhir. Buka ulang menu dari kode QR untuk
              memulai sesi baru.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Link
              href={menuHref}
              className={cn(buttonVariants({ variant: "outline", size: "sm" }))}
            >
              <ChevronLeft aria-hidden />
              Kembali ke menu
            </Link>
          </CardContent>
        </Card>
      ) : null}

      {load.status === "error" ? (
        <Alert variant="destructive">
          <AlertTitle>Gagal memuat pesanan</AlertTitle>
          <AlertDescription className="flex flex-col items-start gap-3">
            <span>{load.message}</span>
            <Button
              variant="outline"
              size="sm"
              disabled={refreshing}
              onClick={refresh}
            >
              {refreshing ? (
                <LoaderCircle className="animate-spin" aria-hidden />
              ) : (
                <RefreshCw aria-hidden />
              )}
              Coba lagi
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}

      {order ? (
        <>
          <section aria-labelledby="status-heading">
            <article className="flex flex-col gap-gutter-md rounded-md bg-card p-gutter-lg">
              <div className="flex items-center justify-between gap-gutter-sm">
                <span
                  className={cn(
                    "flex size-10 shrink-0 items-center justify-center rounded-full",
                    statusToneClasses(order.status),
                  )}
                >
                  {statusTone(order.status) === "pending" ? (
                    <Clock className="size-5" aria-hidden />
                  ) : statusTone(order.status) === "failed" ? (
                    <TriangleAlert className="size-5" aria-hidden />
                  ) : (
                    <PackageCheck className="size-5" aria-hidden />
                  )}
                </span>
                <span
                  className={cn(
                    "inline-flex items-center rounded-full px-gutter-md py-gutter-xs text-label-sm",
                    statusBadgeClasses(order.status),
                  )}
                >
                  {ORDER_STATUS_LABELS[order.status]}
                </span>
              </div>

              <div className="flex flex-col gap-gutter-xs">
                <h2
                  id="status-heading"
                  className="text-headline-md text-foreground"
                >
                  Status pesanan
                </h2>
                <p className="text-body-md text-muted-foreground">
                  {order.customerMessage}
                </p>
                {order.servingTableName ? (
                  <span className="flex items-center gap-gutter-xs text-body-sm text-muted-foreground">
                    <MapPin className="size-4 shrink-0" aria-hidden />
                    <span>
                      Disajikan di{" "}
                      <span className="font-medium text-foreground">
                        {order.servingTableName}
                      </span>
                    </span>
                  </span>
                ) : null}
              </div>
            </article>
          </section>

          {order.customerName || order.customerPhone || order.customerEmail ? (
            <section
              aria-labelledby="pemesan-heading"
              className="flex flex-col gap-gutter-sm"
            >
              <h2
                id="pemesan-heading"
                className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase"
              >
                Pemesan
              </h2>
              <ul className="overflow-hidden rounded-md bg-card">
                {order.customerName ? (
                  <li className="flex items-center gap-gutter-md px-gutter-lg py-gutter-md">
                    <User
                      className="size-4 shrink-0 text-primary"
                      aria-hidden
                    />
                    <span className="text-body-md text-foreground">
                      {order.customerName}
                    </span>
                  </li>
                ) : null}
                {order.customerPhone ? (
                  <li className="flex items-center gap-gutter-md border-t border-border/40 px-gutter-lg py-gutter-md">
                    <Phone
                      className="size-4 shrink-0 text-primary"
                      aria-hidden
                    />
                    <span className="text-body-md text-foreground">
                      {order.customerPhone}
                    </span>
                  </li>
                ) : null}
                {order.customerEmail ? (
                  <li className="flex items-center gap-gutter-md border-t border-border/40 px-gutter-lg py-gutter-md">
                    <Mail
                      className="size-4 shrink-0 text-primary"
                      aria-hidden
                    />
                    <span className="text-body-md text-foreground">
                      {order.customerEmail}
                    </span>
                  </li>
                ) : null}
              </ul>
            </section>
          ) : null}

          <section
            aria-labelledby="restoran-heading"
            className="flex flex-col gap-gutter-sm"
          >
            <h2
              id="restoran-heading"
              className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase"
            >
              Restoran
            </h2>
            <ul className="divide-y divide-border/40 overflow-hidden rounded-md bg-card">
              {order.subOrders.map((sub) => (
                <GuestSubOrderRow
                  key={sub.id}
                  sub={sub}
                  onCancel={(reason) =>
                    cancelGuestSubOrder(
                      participantToken,
                      orderToken,
                      sub.id,
                      reason || undefined,
                    ).then(handleCancelled)
                  }
                />
              ))}
            </ul>
          </section>

          <section aria-label="Ringkasan Total">
            <ul className="overflow-hidden rounded-md bg-card">
              <li className="flex items-center justify-between px-gutter-lg py-gutter-md">
                <span className="text-headline-md text-foreground">Total</span>
                <span className="text-headline-md text-foreground tabular-nums">
                  {formatCurrency(order.totalAmount)}
                </span>
              </li>
              <li className="flex items-center justify-between border-t border-border/40 px-gutter-lg py-gutter-md">
                <span className="text-body-md text-muted-foreground">
                  Pembayaran
                </span>
                <span
                  className={cn(
                    "inline-flex items-center rounded-full px-gutter-md py-gutter-xs text-label-sm",
                    paymentBadgeClasses(payment?.status ?? order.paymentStatus),
                  )}
                >
                  {
                    PAYMENT_STATUS_LABELS[
                      payment?.status ?? order.paymentStatus
                    ]
                  }
                </span>
              </li>
            </ul>

            {payment?.status === "UNPAID" ? (
              <p className="px-gutter-xs pt-gutter-sm text-body-sm text-muted-foreground">
                Tunjukkan kode pesanan{" "}
                <span className="font-medium text-foreground">
                  {order.orderReference}
                </span>{" "}
                ke kasir untuk membayar. Statusnya akan diperbarui di sini.
              </p>
            ) : null}
          </section>

          <section aria-label="Aksi Pesanan" className="pt-gutter-xs">
            <Link
              href={menuHref}
              className={cn(
                buttonVariants({ variant: "secondary", size: "lg" }),
                "h-11 w-full rounded-full text-label-lg",
              )}
            >
              <UtensilsCrossed aria-hidden />
              Pesan lagi
            </Link>
          </section>
        </>
      ) : null}
    </GuestShell>
  );
}

/** How often an open order is re-checked while the customer waits (ADR-040). */
const POLL_INTERVAL_MS = 10_000;

/**
 * The one-time allow prompt for guest order notifications (ADR-045).
 * Notifications are automatic: once the browser grants permission the device is
 * subscribed and this disappears. There is deliberately no on/off control — a
 * button that could be clicked again risks turning notifications back off. So
 * this only ever asks: it renders while the permission is still unasked, and its
 * action requests it. A browser without push support, a server without VAPID
 * keys, or a site the user blocked renders nothing.
 */
function GuestNotificationsPrompt({ push }: { push: PushNotifications }) {
  const toast = useToast();
  const busy = push.state === "busy";

  useEffect(() => {
    if (push.error) toast.error(push.error);
  }, [push.error, toast]);

  if (push.state !== "prompt" && !busy) return null;

  return (
    <Alert className="bg-card">
      <BellRing aria-hidden />
      <AlertTitle>Dapatkan kabar status pesanan</AlertTitle>
      <AlertDescription className="flex flex-col items-start gap-gutter-sm">
        <span>
          Izinkan notifikasi agar kami kabari begitu status pesanan berubah,
          tanpa perlu menyegarkan halaman.
        </span>
        <Button
          type="button"
          disabled={busy}
          onClick={() => void push.requestPermission()}
          className="min-h-11 w-full rounded-full px-gutter-lg text-label-lg"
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

/** An order is closed once no restaurant is still working its sub-order. */
function isTerminalStatus(status: OrderStatus): boolean {
  return (
    status === "COMPLETED" ||
    status === "PARTIALLY_COMPLETED" ||
    status === "REJECTED" ||
    status === "CANCELLED"
  );
}

/**
 * One restaurant row: the restaurant and its current status, with the customer's
 * cancel action while the sub-order still awaits the restaurant's confirmation
 * (ADR-040). Once the restaurant confirms, the customer can no longer cancel it
 * and the control is gone. Cancelling opens a bottom sheet with an optional
 * reason; the row owns its own form state so the list stays a simple map.
 */
export function GuestSubOrderRow({
  sub,
  onCancel,
}: {
  sub: GuestSubOrder;
  /** Resolves when the cancellation succeeded; rejects with the API error. */
  onCancel: (reason: string) => Promise<void>;
}) {
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const toast = useToast();

  const cancellable = sub.status === "PENDING_CONFIRMATION";

  async function confirm() {
    setBusy(true);
    try {
      await onCancel(reason.trim());
    } catch (cause) {
      toast.error(
        cause instanceof ApiError ? cause.message : "Pembatalan gagal.",
      );
      setBusy(false);
    }
  }

  function close() {
    setOpen(false);
    setReason("");
  }

  return (
    <li className="flex items-center justify-between gap-gutter-md px-gutter-lg py-gutter-md">
      <div className="flex min-w-0 items-center gap-gutter-md">
        <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-muted">
          <Store className="size-5 text-primary" aria-hidden />
        </span>
        <div className="flex min-w-0 flex-col">
          <span className="truncate text-headline-md text-foreground">
            {sub.restaurantName}
          </span>
          <span className="text-body-sm text-muted-foreground">
            {SUB_ORDER_STATUS_LABELS[sub.status]}
          </span>
        </div>
      </div>

      {cancellable ? (
        <button
          type="button"
          onClick={() => setOpen(true)}
          className="inline-flex min-h-9 shrink-0 items-center justify-center rounded-full bg-error-container px-gutter-md py-gutter-xs text-label-sm text-on-error-container transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
        >
          Batalkan
        </button>
      ) : null}

      {cancellable && open ? (
        <div className="fixed inset-0 z-50 mx-auto flex max-w-md flex-col justify-end">
          <button
            type="button"
            aria-label="Tutup"
            className="absolute inset-0 bg-foreground/40 backdrop-blur-xs"
            onClick={close}
          />
          <div
            role="dialog"
            aria-modal="true"
            aria-label={`Batalkan pesanan di ${sub.restaurantName}`}
            className="relative flex flex-col overflow-hidden rounded-t-xl bg-background px-page-margin pt-gutter-sm pb-gutter-xl shadow-xl"
          >
            <span
              className="mx-auto h-1 w-9 rounded-full bg-border"
              aria-hidden
            />

            <div className="flex flex-col gap-gutter-xs pt-gutter-lg pb-gutter-md text-center">
              <h2 className="text-headline-md text-foreground">
                Batalkan Pesanan?
              </h2>
              <p className="text-body-md text-muted-foreground">
                Pesanan Anda di {sub.restaurantName} akan dibatalkan dan tidak
                diproses oleh dapur.
              </p>
            </div>

            <label
              htmlFor={`cancel-reason-${sub.id}`}
              className="pb-gutter-sm text-label-md text-muted-foreground"
            >
              Alasan pembatalan (opsional)
            </label>
            <div className="overflow-hidden rounded-md bg-card">
              <textarea
                id={`cancel-reason-${sub.id}`}
                value={reason}
                rows={2}
                maxLength={300}
                disabled={busy}
                placeholder="Mis. salah memesan"
                onChange={(event) => setReason(event.target.value)}
                className="w-full resize-none border-0 bg-transparent p-gutter-lg text-body-md text-foreground outline-none placeholder:text-muted-foreground focus:ring-0 disabled:opacity-50"
              />
            </div>

            <div className="flex flex-col gap-gutter-sm pt-gutter-lg">
              <Button
                type="button"
                size="lg"
                variant="destructive"
                className="h-11 w-full rounded-full text-label-lg"
                disabled={busy}
                onClick={() => void confirm()}
              >
                {busy ? (
                  <LoaderCircle className="animate-spin" aria-hidden />
                ) : null}
                Batalkan Pesanan
              </Button>
              <Button
                type="button"
                size="lg"
                variant="secondary"
                className="h-11 w-full rounded-full text-label-lg"
                disabled={busy}
                onClick={close}
              >
                Kembali
              </Button>
            </div>
          </div>
        </div>
      ) : null}
    </li>
  );
}

/** "pending" is still awaiting action, "failed" is rejected/cancelled/partial. */
type Tone = "pending" | "progress" | "done" | "failed";

function statusTone(status: OrderStatus): Tone {
  switch (status) {
    case "COMPLETED":
      return "done";
    case "REJECTED":
    case "CANCELLED":
    case "PARTIALLY_COMPLETED":
      return "failed";
    case "PENDING":
      return "pending";
    default:
      return "progress";
  }
}

/** Icon chip fill for the aggregate status card. */
function statusToneClasses(status: OrderStatus): string {
  switch (statusTone(status)) {
    case "done":
      return "bg-emerald-500/10 text-emerald-600";
    case "failed":
      return "bg-error-container text-on-error-container";
    case "pending":
      return "bg-tertiary-container text-on-tertiary-container";
    default:
      return "bg-secondary text-secondary-foreground";
  }
}

/** Pill fill shared by the aggregate status and each restaurant's status. */
function statusBadgeClasses(status: OrderStatus | SubOrderStatus): string {
  switch (status) {
    case "COMPLETED":
      return "bg-emerald-500/10 text-emerald-600";
    case "REJECTED":
    case "CANCELLED":
    case "PARTIALLY_COMPLETED":
      return "bg-error-container text-on-error-container";
    case "PENDING":
    case "PENDING_CONFIRMATION":
      return "bg-tertiary-container text-on-tertiary-container";
    default:
      return "bg-secondary text-secondary-foreground";
  }
}

/**
 * Pill fill for the customer's payment state (ADR-043/ADR-047). "Paid" reads as
 * done (green); "unpaid" and a reserved online collection are pending; an
 * expired or failed collection reads as an error.
 */
export function paymentBadgeClasses(status: PaymentStatus): string {
  switch (status) {
    case "PAID":
      return "bg-emerald-500/10 text-emerald-600";
    case "EXPIRED":
    case "FAILED":
      return "bg-error-container text-on-error-container";
    default:
      return "bg-tertiary-container text-on-tertiary-container";
  }
}
