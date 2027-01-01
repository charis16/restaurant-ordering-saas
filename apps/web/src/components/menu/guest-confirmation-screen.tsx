"use client";

import { useCallback, useEffect, useState } from "react";
import type { ReactNode } from "react";
import Link from "next/link";
import {
  CheckCircle2,
  ChevronLeft,
  LoaderCircle,
  Mail,
  MapPin,
  Phone,
  QrCode,
  ReceiptText,
  RefreshCw,
  TimerOff,
  TriangleAlert,
  User,
  UtensilsCrossed,
  Wallet,
} from "lucide-react";

import { GuestNavBar, GuestShell } from "@/components/menu/guest-shell";
import {
  GuestSubOrderRow,
  paymentBadgeClasses,
} from "@/components/menu/guest-order-screen";
import { PaymentMethodOption } from "@/components/menu/guest-payment-screen";
import { QrisPaymentCard } from "@/components/menu/guest-qris-payment";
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
  createQrisPayment,
  fetchGuestOrder,
} from "@/lib/api/public";
import type {
  GuestOrder,
  OrderStatus,
  PaymentMethod,
  PaymentStatus,
  SubOrderStatus,
} from "@/lib/api/types";
import {
  guestPayment,
  ORDER_STATUS_LABELS,
  PAYMENT_METHOD_LABELS,
  PAYMENT_STATUS_LABELS,
} from "@/lib/api/types";
import { formatCurrency } from "@/lib/format";
import { cn } from "@/lib/utils";

/**
 * The Order Confirmation screen (Menu → Cart → Payment → Confirmation →
 * Tracking). It reports what the server says about the order and its
 * collection, and nothing else: a cashier order is never shown as paid
 * (ADR-043), and an online QRIS collection shows its scannable QR, a countdown
 * to the server's expiry, and the state the backend reports (ADR-047).
 * Refreshing or reopening re-reads the same order and reuses the live QR — it
 * never starts a new charge. Starting or renewing a charge happens only on an
 * explicit tap.
 */

/** How often a still-pending online collection is re-checked (ADR-047). */
const POLL_INTERVAL_MS = 10_000;

type Load =
  | { status: "loading" }
  | { status: "not-found" }
  | { status: "expired" }
  | { status: "error"; message: string }
  | { status: "ready"; order: GuestOrder };

type Props = {
  participantToken: string;
  /** The public order token (or the participant's idempotency key on recovery). */
  orderToken: string;
  /** The live Order Tracking screen for this order. */
  trackingHref: string;
  /** Back to the unified menu for this location. */
  menuHref: string;
};

export function GuestConfirmationScreen({
  participantToken,
  orderToken,
  trackingHref,
  menuHref,
}: Props) {
  const toast = useToast();
  const [load, setLoad] = useState<Load>({ status: "loading" });
  const [reloadToken, setReloadToken] = useState(0);
  const [refreshing, setRefreshing] = useState(false);
  const [renewing, setRenewing] = useState(false);
  const [retryMethod, setRetryMethod] = useState<PaymentMethod>("QRIS");
  // Once the customer picks the counter over a fresh online charge, the screen
  // reports the cashier collection the order was created with instead of the
  // lapsed online attempt (ADR-043). It is a reading choice for this session —
  // no payment is created — so a reload simply offers the retry again.
  const [settledOnCashier, setSettledOnCashier] = useState(false);

  useEffect(() => {
    let cancelled = false;

    void (async () => {
      try {
        const order = await fetchGuestOrder(participantToken, orderToken);
        if (!cancelled) setLoad({ status: "ready", order });
      } catch (cause) {
        if (cancelled) return;
        setLoad((current) => {
          // A poll that fails keeps the last good order on screen, so a
          // temporary network blip never reads as a failed payment (ADR-047).
          if (current.status === "ready") return current;
          if (cause instanceof ApiError && cause.code === "NOT_FOUND") {
            return { status: "not-found" };
          }
          if (cause instanceof ApiError && cause.code === "UNAUTHORIZED") {
            return { status: "expired" };
          }
          return {
            status: "error",
            message:
              cause instanceof ApiError
                ? cause.message
                : "Pesanan tidak dapat dimuat.",
          };
        });
      } finally {
        if (!cancelled) setRefreshing(false);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [participantToken, orderToken, reloadToken]);

  const order = load.status === "ready" ? load.order : null;
  // The collection the customer acted on: the online QRIS payment when one
  // exists, else the cashier row (ADR-043/ADR-047).
  const payment = order ? guestPayment(order) : null;
  const qris = order?.payment?.method === "QRIS" ? order.payment : null;
  const awaitingPayment = qris?.status === "PENDING";
  // Only the provider-issued image url is ever shown as the QR.
  const qrImageUrl = awaitingPayment ? qris?.qrImageUrl : undefined;

  // The online attempt lapsed (expired or rejected) and the order is still
  // open, so a fresh charge is possible — the same condition the server gates
  // `CreateQrisPayment` on, so the action can never be offered when it would be
  // refused with a conflict (ADR-047).
  const lapsedOnline =
    payment?.method === "QRIS" &&
    (payment.status === "EXPIRED" || payment.status === "FAILED") &&
    order?.status !== "CANCELLED" &&
    order?.status !== "REJECTED";
  const showRetry = lapsedOnline && !settledOnCashier;

  // What the screen reports: the lapsed online attempt, or the cashier
  // collection once the customer chose the counter.
  const collection =
    order && payment
      ? settledOnCashier
        ? { method: "CASH" as PaymentMethod, status: order.paymentStatus }
        : payment
      : null;

  // The order is still in flight while the kitchen has something left to do with
  // it (every status except the terminal ones), so the screen keeps re-reading
  // it until the food is done.
  const orderInFlight =
    order !== null &&
    order.status !== "COMPLETED" &&
    order.status !== "PARTIALLY_COMPLETED" &&
    order.status !== "REJECTED" &&
    order.status !== "CANCELLED";

  // Poll while the order is in flight, so a settled payment — and the
  // restaurant's automatic confirmation — land on this screen without a reload.
  // It only re-reads the order, never the charge endpoint, and stops on a
  // terminal status and on unmount (ADR-047).
  useEffect(() => {
    if (!orderInFlight) return;

    const timer = window.setInterval(
      () => setReloadToken((value) => value + 1),
      POLL_INTERVAL_MS,
    );

    return () => window.clearInterval(timer);
  }, [orderInFlight]);

  /** Re-reads the backend when the countdown reaches the server's expiry. */
  const handleQrExpired = useCallback(() => {
    setReloadToken((value) => value + 1);
  }, []);

  /**
   * Starts a fresh online collection on an explicit tap — the only way a new
   * charge is ever created here (ADR-047).
   */
  const renewQr = useCallback(async () => {
    setRenewing(true);
    try {
      await createQrisPayment(participantToken, orderToken);
      setReloadToken((value) => value + 1);
    } catch (cause) {
      toast.error(
        cause instanceof ApiError
          ? cause.message
          : "Gagal membuat kode QR baru. Coba lagi.",
      );
    } finally {
      setRenewing(false);
    }
  }, [orderToken, participantToken, toast]);

  /** Refetches the order without dropping the current view to a skeleton. */
  const refresh = useCallback(() => {
    setRefreshing(true);
    setReloadToken((value) => value + 1);
  }, []);

  /** Replaces the view with the server's response after a cancellation. */
  const handleCancelled = useCallback((updated: GuestOrder) => {
    setLoad({ status: "ready", order: updated });
  }, []);

  return (
    <GuestShell
      nav={
        <GuestNavBar
          backHref={menuHref}
          title="Konfirmasi"
          trailing={
            <button
              type="button"
              aria-label="Muat ulang status pembayaran"
              disabled={refreshing}
              onClick={refresh}
              className="inline-flex size-9 items-center justify-center rounded-full text-primary transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-60 disabled:opacity-50"
            >
              <RefreshCw
                className={cn("size-5", refreshing && "animate-spin")}
                aria-hidden
              />
            </button>
          }
        />
      }
      footer={
        order && collection ? (
          <div className="fixed inset-x-0 bottom-0 z-30 mx-auto max-w-md border-t border-border/30 bg-card/90 px-page-margin py-gutter-md backdrop-blur-md">
            <div className="flex items-center gap-gutter-sm">
              <Link
                href={menuHref}
                className={cn(
                  buttonVariants({ variant: "secondary", size: "lg" }),
                  "h-11 flex-1 rounded-full text-label-lg",
                )}
              >
                <UtensilsCrossed aria-hidden />
                Pesan Lagi
              </Link>
              <Link
                href={trackingHref}
                className={cn(
                  buttonVariants({ variant: "default", size: "lg" }),
                  "h-11 flex-1 rounded-full text-label-lg",
                )}
              >
                <ReceiptText aria-hidden />
                Lihat Pesanan
              </Link>
            </div>
          </div>
        ) : null
      }
    >
      {load.status === "loading" ? (
        <div className="flex flex-col gap-section">
          <Skeleton className="h-28 w-full rounded-md" />
          <Skeleton className="h-48 w-full rounded-md" />
          <Skeleton className="h-32 w-full rounded-md" />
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
              Tautan konfirmasi ini tidak berlaku di perangkat ini. Pastikan
              Anda membukanya dari perangkat yang sama saat memesan.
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
              onClick={() => setReloadToken((value) => value + 1)}
            >
              <RefreshCw aria-hidden />
              Coba lagi
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}

      {order && collection ? (
        <>
          <section aria-label="Status pembayaran">
            <PaymentStatusCard payment={collection} />
          </section>

          {showRetry ? (
            <RetryPaymentSection
              value={retryMethod}
              busy={renewing}
              onChange={setRetryMethod}
              onSubmit={
                retryMethod === "QRIS"
                  ? () => void renewQr()
                  : () => setSettledOnCashier(true)
              }
            />
          ) : null}

          {awaitingPayment ? (
            <QrisPaymentCard
              qrImageUrl={qrImageUrl}
              orderToken={orderToken}
              participantToken={participantToken}
              amount={order.totalAmount}
              orderReference={order.orderReference}
              expiresAt={qris?.expiresAt}
              onExpired={handleQrExpired}
            />
          ) : null}

          <section aria-labelledby="details-heading">
            <h2
              id="details-heading"
              className="px-gutter-xs pb-gutter-sm text-label-md tracking-wide text-muted-foreground uppercase"
            >
              Detail Pesanan
            </h2>
            <ul className="overflow-hidden rounded-md bg-card">
              <DetailRow label="Nomor pesanan">
                <span className="font-medium text-foreground">
                  {order.orderReference}
                </span>
              </DetailRow>
              {order.servingTableName ? (
                <DetailRow label="Meja">
                  <span className="inline-flex items-center gap-gutter-xs text-foreground">
                    <MapPin
                      className="size-4 shrink-0 text-primary"
                      aria-hidden
                    />
                    {order.servingTableName}
                  </span>
                </DetailRow>
              ) : null}
              {order.customerName ? (
                <DetailRow label="Nama pemesan">
                  <span className="inline-flex items-center gap-gutter-xs text-foreground">
                    <User
                      className="size-4 shrink-0 text-primary"
                      aria-hidden
                    />
                    {order.customerName}
                  </span>
                </DetailRow>
              ) : null}
              {order.customerPhone ? (
                <DetailRow label="Telepon">
                  <span className="inline-flex items-center gap-gutter-xs text-foreground">
                    <Phone
                      className="size-4 shrink-0 text-primary"
                      aria-hidden
                    />
                    {order.customerPhone}
                  </span>
                </DetailRow>
              ) : null}
              {order.customerEmail ? (
                <DetailRow label="Email">
                  <span className="inline-flex items-center gap-gutter-xs text-foreground">
                    <Mail
                      className="size-4 shrink-0 text-primary"
                      aria-hidden
                    />
                    {order.customerEmail}
                  </span>
                </DetailRow>
              ) : null}
              <DetailRow label="Metode pembayaran">
                <span className="inline-flex items-center gap-gutter-xs text-foreground">
                  {collection.method === "QRIS" ? (
                    <QrCode
                      className="size-4 shrink-0 text-primary"
                      aria-hidden
                    />
                  ) : (
                    <Wallet
                      className="size-4 shrink-0 text-primary"
                      aria-hidden
                    />
                  )}
                  {PAYMENT_METHOD_LABELS[collection.method]}
                </span>
              </DetailRow>
              <DetailRow label="Status pembayaran">
                <span
                  className={cn(
                    "inline-flex items-center rounded-full px-gutter-md py-gutter-xs text-label-sm",
                    paymentBadgeClasses(collection.status),
                  )}
                >
                  {PAYMENT_STATUS_LABELS[collection.status]}
                </span>
              </DetailRow>
              <DetailRow label="Status pesanan">
                <span
                  className={cn(
                    "inline-flex items-center rounded-full px-gutter-md py-gutter-xs text-label-sm",
                    statusBadgeClasses(order.status),
                  )}
                >
                  {ORDER_STATUS_LABELS[order.status]}
                </span>
              </DetailRow>
              <DetailRow label="Total">
                <span className="text-headline-md text-foreground tabular-nums">
                  {formatCurrency(order.totalAmount)}
                </span>
              </DetailRow>
            </ul>
          </section>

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
        </>
      ) : null}
    </GuestShell>
  );
}

/** One label/value row in the order-details list. */
function DetailRow({
  label,
  children,
}: {
  label: string;
  children: ReactNode;
}) {
  return (
    <li className="flex items-center justify-between gap-gutter-md border-b border-border/40 px-gutter-lg py-gutter-md last:border-b-0">
      <span className="shrink-0 text-body-md text-muted-foreground">
        {label}
      </span>
      <span className="min-w-0 text-right text-body-md">{children}</span>
    </li>
  );
}

/**
 * The primary block: what the backend reports about the collection. A pending
 * or paid QRIS collection never offers cashier payment, so it cannot be used to
 * bypass it (ADR-047); the action that starts a fresh charge lives in the retry
 * section below, never here.
 */
function PaymentStatusCard({
  payment,
}: {
  payment: { method: PaymentMethod; status: PaymentStatus };
}) {
  if (payment.status === "PENDING") {
    return (
      <StatusArticle
        tone="pending"
        icon={<QrCode className="size-6" aria-hidden />}
        title="Menunggu pembayaran QRIS"
        description="Pesanan sudah dibuat. Selesaikan pembayaran dengan memindai kode QR di bawah ini. Halaman ini diperbarui otomatis."
      />
    );
  }

  if (payment.status === "PAID") {
    return (
      <StatusArticle
        tone="success"
        icon={<CheckCircle2 className="size-6" aria-hidden />}
        title="Pembayaran berhasil"
        description={
          payment.method === "QRIS"
            ? "Pembayaran QRIS Anda sudah dikonfirmasi. Pesanan diteruskan ke restoran."
            : "Pembayaran Anda sudah dikonfirmasi kasir. Pesanan diteruskan ke restoran."
        }
      />
    );
  }

  if (payment.status === "EXPIRED" || payment.status === "FAILED") {
    const expired = payment.status === "EXPIRED";
    return (
      <StatusArticle
        tone="error"
        icon={
          expired ? (
            <TimerOff className="size-6" aria-hidden />
          ) : (
            <TriangleAlert className="size-6" aria-hidden />
          )
        }
        title={expired ? "Pembayaran QRIS kedaluwarsa" : "Pembayaran gagal"}
        description={
          expired
            ? "Batas waktu pembayaran QRIS telah habis. Pilih metode pembayaran ulang di bawah untuk melanjutkan pesanan Anda."
            : "Pembayaran QRIS tidak berhasil. Pilih metode pembayaran ulang di bawah untuk melanjutkan pesanan Anda."
        }
      />
    );
  }

  // Cash and still owed: the cashier collects it (ADR-043).
  return (
    <StatusArticle
      tone="success"
      icon={<CheckCircle2 className="size-6" aria-hidden />}
      title="Pesanan berhasil dibuat"
      description="Tunjukkan nomor pesanan ini ke kasir untuk membayar. Pesanan Anda sudah diteruskan ke restoran."
    />
  );
}

/**
 * How to continue after the online attempt lapsed: start a fresh QRIS charge
 * (the only path that creates a charge) or fall back to the counter. The two are
 * the same choice the Payment step offers, so they share its radio row
 * (`PaymentMethodOption`); only the following action differs.
 */
function RetryPaymentSection({
  value,
  busy,
  onChange,
  onSubmit,
}: {
  value: PaymentMethod;
  busy: boolean;
  onChange: (value: PaymentMethod) => void;
  onSubmit: () => void;
}) {
  const qris = value === "QRIS";
  return (
    <section
      aria-labelledby="retry-heading"
      className="flex flex-col gap-gutter-sm"
    >
      <h2
        id="retry-heading"
        className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase"
      >
        Pilih Pembayaran Ulang
      </h2>

      <div
        role="radiogroup"
        aria-labelledby="retry-heading"
        className="flex flex-col overflow-hidden rounded-md bg-card"
      >
        <PaymentMethodOption
          icon={<QrCode className="size-5" aria-hidden />}
          title="Bayar Ulang dengan QRIS"
          description="Buat kode QRIS baru · Berlaku 15 menit"
          selected={qris}
          disabled={busy}
          onSelect={() => onChange("QRIS")}
        />
        <PaymentMethodOption
          icon={<Wallet className="size-5" aria-hidden />}
          title="Bayar di Kasir"
          description="Bayar tunai atau kartu langsung di kasir"
          selected={value === "CASH"}
          disabled={busy}
          onSelect={() => onChange("CASH")}
          divider
        />
      </div>

      <Button
        type="button"
        size="lg"
        className="mt-gutter-xs h-11 w-full rounded-full text-label-lg"
        disabled={busy}
        onClick={onSubmit}
      >
        {busy ? (
          <LoaderCircle className="animate-spin" aria-hidden />
        ) : qris ? (
          <QrCode aria-hidden />
        ) : (
          <Wallet aria-hidden />
        )}
        {busy
          ? "Membuat kode QR…"
          : qris
            ? "Buat Kode QRIS Baru"
            : "Lanjutkan Bayar di Kasir"}
      </Button>
    </section>
  );
}

/** The shared shell for the status block: tone-tinted icon, title, description. */
function StatusArticle({
  tone,
  icon,
  title,
  description,
}: {
  tone: "success" | "pending" | "error";
  icon: ReactNode;
  title: string;
  description: string;
}) {
  const toneClasses = {
    success: "bg-emerald-500/10 text-emerald-600",
    pending: "bg-tertiary-container text-on-tertiary-container",
    error: "bg-error-container text-on-error-container",
  }[tone];

  return (
    <article className="flex flex-col items-center gap-gutter-sm rounded-md bg-card p-gutter-xl text-center">
      <span
        className={cn(
          "flex size-12 items-center justify-center rounded-full",
          toneClasses,
        )}
      >
        {icon}
      </span>
      <h1 className="text-headline-lg text-foreground">{title}</h1>
      <p className="text-body-md text-muted-foreground">{description}</p>
    </article>
  );
}

/** Pill fill for an order or sub-order status, shared with the tracking screen. */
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
