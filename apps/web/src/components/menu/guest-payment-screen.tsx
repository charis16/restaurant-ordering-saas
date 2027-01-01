"use client";

import { useCallback, useEffect, useState } from "react";
import type { ReactNode } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  LoaderCircle,
  Mail,
  MapPin,
  Phone,
  QrCode,
  ShoppingBag,
  Store,
  User,
  Wallet,
} from "lucide-react";

import { GuestNavBar, GuestShell } from "@/components/menu/guest-shell";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { ApiError } from "@/lib/api/client";
import {
  checkoutGuest,
  createQrisPayment,
  fetchGuestCart,
} from "@/lib/api/public";
import type { Cart } from "@/lib/api/types";
import { formatCurrency } from "@/lib/format";
import { cn } from "@/lib/utils";

/**
 * The customer Payment step (Menu → Cart → Payment → Confirmation → Tracking).
 * It reviews the server-persisted cart, captures the customer's contact details,
 * lets the customer choose how to pay, and creates the order only when the
 * customer confirms "Buat Pesanan". The table is the QR-resolved one and is
 * read-only. Choosing QRIS starts an online collection for the order right after
 * checkout (ADR-047); the QR itself and its status live on the Confirmation
 * screen. No amount is ever sent — the server prices the order and the charge.
 */

/** How the customer pays: cashier (ADR-043) or online QRIS (ADR-047). */
type PaymentChoice = "CASH" | "QRIS";

type Load =
  | { status: "loading" }
  | { status: "error"; expired: boolean; message: string }
  | { status: "ready"; cart: Cart };

type Props = {
  locationToken: string;
  participantToken: string;
  /** e.g. "Meja 12 · Food Court XYZ" — the QR-resolved table, read-only. */
  locationLabel: string;
  /** Back to the cart (the previous step). */
  cartHref: string;
  /** Back to the unified menu for this location. */
  menuHref: string;
};

/** Server-enforced customer-info bounds (mirrors the orders schema). */
const MAX_NAME_LENGTH = 120;
const MAX_PHONE_LENGTH = 32;
const MAX_EMAIL_LENGTH = 254;
const EMAIL_PATTERN = /^[^@\s]+@[^@\s]+\.[^@\s]+$/;

export function GuestPaymentScreen({
  locationToken,
  participantToken,
  locationLabel,
  cartHref,
  menuHref,
}: Props) {
  const router = useRouter();
  const toast = useToast();

  const [load, setLoad] = useState<Load>({ status: "loading" });

  const [name, setName] = useState("");
  const [phone, setPhone] = useState("");
  const [email, setEmail] = useState("");
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [submitting, setSubmitting] = useState(false);
  const [paymentChoice, setPaymentChoice] = useState<PaymentChoice>("QRIS");

  // One idempotency key per Payment session, so a retry after a lost response
  // returns the same order instead of creating a second one (ADR-026).
  const [idempotencyKey] = useState(() => newIdempotencyKey());

  useEffect(() => {
    let cancelled = false;

    void (async () => {
      try {
        const cart = await fetchGuestCart(locationToken, participantToken);
        if (!cancelled) setLoad({ status: "ready", cart });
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
              : "Pesanan tidak dapat dimuat.",
        });
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [locationToken, participantToken]);

  const cart = load.status === "ready" ? load.cart : null;
  const empty = cart !== null && cart.groups.length === 0;
  const hasUnavailable =
    cart?.groups.some((group) =>
      group.items.some((item) => !item.isAvailable),
    ) ?? false;

  const handleSubmit = useCallback(async () => {
    const errors = validateCustomer(name, phone, email);
    const keys = Object.keys(errors);
    if (keys.length > 0) {
      setFieldErrors(errors);
      // The first field error is also raised as a toast: the inline message
      // sits at the top of the form, which can be scrolled out of view behind
      // the fixed footer, leaving the user without any visible feedback.
      toast.error(errors[keys[0]]);
      return;
    }
    setFieldErrors({});

    setSubmitting(true);
    let orderRef: string | null = null;
    try {
      const result = await checkoutGuest(participantToken, {
        idempotencyKey,
        customerName: name.trim(),
        customerPhone: phone.trim() || undefined,
        customerEmail: email.trim() || undefined,
      });
      // The raw public order token is returned once (a retry omits it), so fall
      // back to the idempotency key, which resolves the same order on the
      // participant-scoped recovery path (ADR-021/ADR-030).
      orderRef = result.order.publicOrderToken ?? idempotencyKey;
      // Start the online collection on the customer's explicit confirmation,
      // once (ADR-047). It is never fired from a render or a poll. A charge that
      // does not start keeps the customer here so a retry re-runs the idempotent
      // checkout and charge instead of landing on a confusing order state.
      if (paymentChoice === "QRIS") {
        await createQrisPayment(participantToken, orderRef);
      }
      router.replace(
        `/qr/${encodeURIComponent(locationToken)}/confirmation/${encodeURIComponent(orderRef)}`,
      );
    } catch (cause) {
      if (cause instanceof ApiError && cause.code === "UNAUTHORIZED") {
        setLoad({ status: "error", expired: true, message: cause.message });
        return;
      }
      if (!orderRef) {
        if (cause instanceof ApiError && cause.code === "VALIDATION_ERROR") {
          setFieldErrors(detailsToFieldErrors(cause.details));
        }
        toast.error(
          cause instanceof ApiError ? cause.message : "Pesanan gagal dibuat.",
        );
        return;
      }
      toast.error(
        cause instanceof ApiError
          ? cause.message
          : "Gagal memulai pembayaran QRIS. Coba lagi.",
      );
    } finally {
      setSubmitting(false);
    }
  }, [
    email,
    idempotencyKey,
    locationToken,
    name,
    participantToken,
    paymentChoice,
    phone,
    router,
    toast,
  ]);

  const primaryDisabled = submitting || empty || hasUnavailable;

  return (
    <GuestShell
      nav={
        <GuestNavBar
          backHref={cartHref}
          backLabel="Keranjang"
          title="Pembayaran"
          trailing={
            cart ? (
              <span className="text-body-sm text-muted-foreground tabular-nums">
                {cart.itemCount} item
              </span>
            ) : null
          }
        />
      }
      footer={
        cart && !empty ? (
          <div className="fixed inset-x-0 bottom-0 z-30 mx-auto flex max-w-md items-center justify-between gap-gutter-md border-t border-border/30 bg-card/90 px-page-margin py-gutter-md backdrop-blur-md">
            <div className="flex flex-col">
              <span className="text-label-sm text-muted-foreground">Total</span>
              <span className="text-headline-md text-foreground tabular-nums">
                {formatCurrency(cart.totalAmount)}
              </span>
            </div>
            <Button
              type="button"
              size="lg"
              className="h-11 shrink-0 rounded-full px-gutter-xl text-label-lg"
              disabled={primaryDisabled}
              onClick={() => void handleSubmit()}
            >
              {submitting ? (
                <LoaderCircle className="animate-spin" aria-hidden />
              ) : null}
              {submitting ? "Membuat pesanan…" : "Buat Pesanan"}
            </Button>
          </div>
        ) : null
      }
    >
      <section aria-label="Pembayaran" className="flex flex-col gap-gutter-xs">
        <h1 className="text-display-lg-mobile text-balance text-foreground">
          Pembayaran
        </h1>
        <p className="text-body-md text-muted-foreground">
          Lengkapi data pemesan lalu konfirmasi pesanan Anda.
        </p>
      </section>

      {load.status === "loading" ? (
        <div className="flex flex-col gap-section">
          <Skeleton className="h-40 w-full rounded-md" />
          <Skeleton className="h-24 w-full rounded-md" />
          <Skeleton className="h-32 w-full rounded-md" />
        </div>
      ) : null}

      {load.status === "error" ? (
        <Alert variant="destructive">
          <AlertTitle>
            {load.expired ? "Sesi telah berakhir" : "Gagal memuat pembayaran"}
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
              Kembali ke menu
            </Link>
          </AlertDescription>
        </Alert>
      ) : null}

      {cart && empty ? (
        <div className="flex flex-col gap-gutter-md">
          <p className="rounded-md bg-card p-gutter-lg text-center text-body-md text-muted-foreground">
            Keranjang masih kosong. Tambahkan item dari menu sebelum membayar.
          </p>
          <Link
            href={menuHref}
            className={cn(
              buttonVariants({ variant: "default", size: "lg" }),
              "h-11 w-full rounded-full text-label-lg",
            )}
          >
            Buka menu
          </Link>
        </div>
      ) : null}

      {cart && !empty ? (
        <>
          <CustomerInfoSection
            name={name}
            phone={phone}
            email={email}
            errors={fieldErrors}
            disabled={submitting}
            onNameChange={setName}
            onPhoneChange={setPhone}
            onEmailChange={setEmail}
          />

          <OrderTypeSection locationLabel={locationLabel} />

          <OrderSummarySection cart={cart} />

          <PaymentMethodSection
            value={paymentChoice}
            disabled={submitting}
            onChange={setPaymentChoice}
          />

          {hasUnavailable ? (
            <p className="rounded-md bg-destructive/10 p-gutter-md text-body-sm text-destructive">
              Beberapa item tidak lagi tersedia. Kembali ke keranjang untuk
              menghapus atau mengubahnya sebelum melanjutkan.
            </p>
          ) : null}
        </>
      ) : null}
    </GuestShell>
  );
}

/** Full name (required), phone and receipt email (optional). */
function CustomerInfoSection({
  name,
  phone,
  email,
  errors,
  disabled,
  onNameChange,
  onPhoneChange,
  onEmailChange,
}: {
  name: string;
  phone: string;
  email: string;
  errors: Record<string, string>;
  disabled: boolean;
  onNameChange: (value: string) => void;
  onPhoneChange: (value: string) => void;
  onEmailChange: (value: string) => void;
}) {
  return (
    <section
      aria-labelledby="customer-heading"
      className="flex flex-col gap-gutter-sm"
    >
      <h2
        id="customer-heading"
        className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase"
      >
        Informasi Pemesan
      </h2>
      <div className="flex flex-col gap-gutter-md overflow-hidden rounded-md bg-card p-gutter-lg">
        <FormField
          id="customer-name"
          label="Nama lengkap"
          required
          icon={<User className="size-4" aria-hidden />}
          error={errors.customerName}
        >
          <Input
            id="customer-name"
            value={name}
            disabled={disabled}
            maxLength={MAX_NAME_LENGTH}
            autoComplete="name"
            placeholder="Nama Anda"
            aria-invalid={errors.customerName ? true : undefined}
            onChange={(event) => onNameChange(event.target.value)}
          />
        </FormField>

        <FormField
          id="customer-phone"
          label="Nomor telepon (opsional)"
          icon={<Phone className="size-4" aria-hidden />}
          error={errors.customerPhone}
        >
          <Input
            id="customer-phone"
            type="tel"
            value={phone}
            disabled={disabled}
            maxLength={MAX_PHONE_LENGTH}
            autoComplete="tel"
            inputMode="tel"
            placeholder="08xx xxxx xxxx"
            aria-invalid={errors.customerPhone ? true : undefined}
            onChange={(event) => onPhoneChange(event.target.value)}
          />
        </FormField>

        <FormField
          id="customer-email"
          label="Email untuk struk (opsional)"
          icon={<Mail className="size-4" aria-hidden />}
          error={errors.customerEmail}
        >
          <Input
            id="customer-email"
            type="email"
            value={email}
            disabled={disabled}
            maxLength={MAX_EMAIL_LENGTH}
            autoComplete="email"
            inputMode="email"
            placeholder="nama@email.com"
            aria-invalid={errors.customerEmail ? true : undefined}
            onChange={(event) => onEmailChange(event.target.value)}
          />
        </FormField>
      </div>
    </section>
  );
}

/** Dine-in order type with the QR-resolved table, read-only to the customer. */
function OrderTypeSection({ locationLabel }: { locationLabel: string }) {
  return (
    <section
      aria-labelledby="type-heading"
      className="flex flex-col gap-gutter-sm"
    >
      <h2
        id="type-heading"
        className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase"
      >
        Tipe Pesanan
      </h2>
      <div className="flex items-center justify-between gap-gutter-md rounded-md bg-card p-gutter-lg">
        <div className="flex min-w-0 items-center gap-gutter-md">
          <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-primary/10 text-primary">
            <ShoppingBag className="size-5" aria-hidden />
          </span>
          <div className="flex min-w-0 flex-col">
            <span className="text-headline-md text-foreground">
              Makan di Tempat
            </span>
            <span className="flex items-center gap-gutter-xs text-body-sm text-muted-foreground">
              <MapPin className="size-4 shrink-0" aria-hidden />
              <span className="truncate">{locationLabel}</span>
            </span>
          </div>
        </div>
        <Badge variant="secondary" className="shrink-0">
          Terkunci
        </Badge>
      </div>
      <p className="px-gutter-xs text-body-sm text-muted-foreground">
        Meja mengikuti kode QR yang Anda pindai dan tidak dapat diubah.
      </p>
    </section>
  );
}

/** Combined order summary: items grouped per restaurant plus the grand total. */
function OrderSummarySection({ cart }: { cart: Cart }) {
  return (
    <section
      aria-labelledby="summary-heading"
      className="flex flex-col gap-gutter-sm"
    >
      <h2
        id="summary-heading"
        className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase"
      >
        Ringkasan Pesanan
      </h2>

      <div className="flex flex-col gap-gutter-sm">
        {cart.groups.map((group) => (
          <div
            key={group.outletId}
            className="overflow-hidden rounded-md bg-card"
          >
            <div className="flex items-center justify-between gap-gutter-sm px-gutter-lg pt-gutter-md pb-gutter-sm">
              <div className="flex min-w-0 items-center gap-gutter-sm">
                <Store className="size-4.5 shrink-0 text-primary" aria-hidden />
                <span className="truncate text-label-md text-foreground">
                  {group.outletName}
                </span>
              </div>
              <span className="shrink-0 text-label-md text-muted-foreground tabular-nums">
                {formatCurrency(group.subtotalAmount)}
              </span>
            </div>

            <ul className="px-gutter-lg pb-gutter-md">
              {group.items.map((line) => (
                <li
                  key={line.id}
                  className="flex items-start justify-between gap-gutter-sm py-gutter-xs"
                >
                  <span className="flex min-w-0 items-start gap-gutter-sm text-body-md text-foreground">
                    <span className="shrink-0 text-muted-foreground tabular-nums">
                      {line.quantity}×
                    </span>
                    <span className="min-w-0">{line.itemName}</span>
                  </span>
                  <span className="shrink-0 text-body-md text-foreground tabular-nums">
                    {formatCurrency(line.lineTotalAmount)}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        ))}
      </div>

      <ul className="overflow-hidden rounded-md bg-card">
        <li className="flex items-center justify-between px-gutter-lg py-gutter-md">
          <span className="text-body-md text-muted-foreground">Subtotal</span>
          <span className="text-body-md text-foreground tabular-nums">
            {formatCurrency(cart.subtotalAmount)}
          </span>
        </li>
        <li className="flex items-center justify-between border-t border-border/40 px-gutter-lg py-gutter-md">
          <span className="text-headline-md text-foreground">Total</span>
          <span className="text-headline-md text-foreground tabular-nums">
            {formatCurrency(cart.totalAmount)}
          </span>
        </li>
      </ul>
    </section>
  );
}

/**
 * Payment method picker: cashier (settles at the counter, ADR-043) or online
 * QRIS (the server starts the collection and returns a scannable QR, ADR-047).
 * Both are equally selectable; the choice only decides what happens after the
 * order is created. No amount is involved.
 */
function PaymentMethodSection({
  value,
  disabled,
  onChange,
}: {
  value: PaymentChoice;
  disabled: boolean;
  onChange: (value: PaymentChoice) => void;
}) {
  return (
    <section
      aria-labelledby="method-heading"
      className="flex flex-col gap-gutter-sm"
    >
      <h2
        id="method-heading"
        className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase"
      >
        Metode Pembayaran
      </h2>

      <div
        role="radiogroup"
        aria-labelledby="method-heading"
        className="flex flex-col overflow-hidden rounded-md bg-card"
      >
        <PaymentMethodOption
          icon={<QrCode className="size-5" aria-hidden />}
          title="QRIS"
          description="Pindai kode QR untuk membayar online sekarang."
          selected={value === "QRIS"}
          disabled={disabled}
          onSelect={() => onChange("QRIS")}
        />
        <PaymentMethodOption
          icon={<Wallet className="size-5" aria-hidden />}
          title="Bayar di Kasir"
          description="Bayar langsung di kasir setelah pesanan dibuat."
          selected={value === "CASH"}
          disabled={disabled}
          onSelect={() => onChange("CASH")}
          divider
        />
      </div>
    </section>
  );
}

/** One radio row: icon, title, description and a selection dot. */
export function PaymentMethodOption({
  icon,
  title,
  description,
  selected,
  disabled,
  onSelect,
  divider,
}: {
  icon: ReactNode;
  title: string;
  description: string;
  selected: boolean;
  disabled: boolean;
  onSelect: () => void;
  divider?: boolean;
}) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={selected}
      disabled={disabled}
      onClick={onSelect}
      className={cn(
        "flex items-center justify-between gap-gutter-md p-gutter-lg text-left transition-colors ease-state-change",
        "focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none",
        divider && "border-t border-border/40",
        !selected && "hover:bg-muted/50",
        disabled && "cursor-not-allowed opacity-60",
      )}
    >
      <div className="flex min-w-0 items-center gap-gutter-md">
        <span
          className={cn(
            "flex size-9 shrink-0 items-center justify-center rounded-full",
            selected
              ? "bg-primary/10 text-primary"
              : "bg-muted text-muted-foreground",
          )}
        >
          {icon}
        </span>
        <div className="flex min-w-0 flex-col">
          <span className="text-headline-md text-foreground">{title}</span>
          <span className="text-body-sm text-muted-foreground">
            {description}
          </span>
        </div>
      </div>
      <span
        className={cn(
          "flex size-5 shrink-0 items-center justify-center rounded-full border-2",
          selected ? "border-primary bg-primary" : "border-border",
        )}
        aria-hidden
      >
        {selected ? (
          <span className="size-2 rounded-full bg-primary-foreground" />
        ) : null}
      </span>
    </button>
  );
}

/** One labelled form field with an optional leading icon and inline error. */
function FormField({
  id,
  label,
  required,
  icon,
  error,
  children,
}: {
  id: string;
  label: string;
  required?: boolean;
  icon?: ReactNode;
  error?: string;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-gutter-xs">
      <Label htmlFor={id} className="text-label-md text-foreground">
        {icon}
        {label}
        {required ? <span className="text-destructive">*</span> : null}
      </Label>
      {children}
      {error ? <p className="text-body-sm text-destructive">{error}</p> : null}
    </div>
  );
}

/** Client-side mirror of the server's customer-field rules (fail fast). */
function validateCustomer(
  name: string,
  phone: string,
  email: string,
): Record<string, string> {
  const errors: Record<string, string> = {};
  const trimmedName = name.trim();
  if (!trimmedName) {
    errors.customerName = "Nama wajib diisi.";
  } else if (trimmedName.length > MAX_NAME_LENGTH) {
    errors.customerName = `Maksimal ${MAX_NAME_LENGTH} karakter.`;
  }

  if (phone.trim().length > MAX_PHONE_LENGTH) {
    errors.customerPhone = `Maksimal ${MAX_PHONE_LENGTH} karakter.`;
  }

  const trimmedEmail = email.trim();
  if (trimmedEmail) {
    if (trimmedEmail.length > MAX_EMAIL_LENGTH) {
      errors.customerEmail = `Maksimal ${MAX_EMAIL_LENGTH} karakter.`;
    } else if (!EMAIL_PATTERN.test(trimmedEmail)) {
      errors.customerEmail = "Format email tidak valid.";
    }
  }

  return errors;
}

/** Maps the API's field-level validation details onto inline field errors. */
function detailsToFieldErrors(
  details: { field?: string; issue: string }[],
): Record<string, string> {
  const errors: Record<string, string> = {};
  for (const detail of details) {
    if (detail.field && !errors[detail.field]) {
      errors[detail.field] = detail.issue;
    }
  }
  return errors;
}

/** A unique idempotency key, with a fallback for non-secure contexts (LAN dev). */
function newIdempotencyKey(): string {
  if (
    typeof crypto !== "undefined" &&
    typeof crypto.randomUUID === "function"
  ) {
    return crypto.randomUUID();
  }
  return `ck_${Date.now().toString(36)}_${Math.random().toString(36).slice(2)}`;
}
