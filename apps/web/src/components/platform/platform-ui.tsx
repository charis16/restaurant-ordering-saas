"use client";

import { ChevronLeft, ChevronRight, RefreshCw } from "lucide-react";
import type { LucideIcon } from "lucide-react";

import { Pill } from "@/components/dashboard/pill";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import {
  ACCOUNT_STATUS_LABELS,
  TENANT_STATUS_LABELS,
  type AccountStatus,
  type TenantStatus,
} from "@/lib/api/types";
import { cn } from "@/lib/utils";

/** Shared building blocks for the Platform Admin screens (iOS surface). */

/** iOS pill for a page's primary action ("Tenant baru", "Akun baru"). */
export const PRIMARY_PILL = "min-h-10 rounded-full px-gutter-lg text-label-md";

/** iOS pill for list-row actions. */
const ROW_PILL =
  "inline-flex min-h-9 shrink-0 items-center justify-center rounded-full px-gutter-md text-label-sm transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:pointer-events-none disabled:opacity-50";
/** Neutral row action (e.g. "Detail"). */
export const ROW_PILL_NEUTRAL = `${ROW_PILL} bg-background text-foreground`;
/** Destructive row action (suspend / deactivate). */
export const ROW_PILL_ERROR = `${ROW_PILL} bg-error-container text-on-error-container`;
/** Restorative row action (activate). */
export const ROW_PILL_TONAL = `${ROW_PILL} bg-secondary text-primary`;

/** Labelled form control with inline validation message or hint. */
export function FormField({
  label,
  htmlFor,
  error,
  hint,
  children,
}: {
  label: string;
  htmlFor: string;
  error?: string;
  hint?: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex flex-col gap-gutter-xs">
      <Label htmlFor={htmlFor}>{label}</Label>
      {children}
      {error ? (
        <p className="text-body-sm text-destructive">{error}</p>
      ) : hint ? (
        <p className="text-body-sm text-muted-foreground">{hint}</p>
      ) : null}
    </div>
  );
}

export function PageHeader({
  title,
  description,
  action,
}: {
  title: string;
  description?: string;
  action?: React.ReactNode;
}) {
  return (
    <header className="flex flex-col gap-gutter-md sm:flex-row sm:items-end sm:justify-between">
      <div className="flex flex-col gap-gutter-xs">
        <h1 className="text-display-lg-mobile text-balance text-foreground lg:text-display-lg">
          {title}
        </h1>
        {description ? (
          <p className="text-body-md text-pretty text-muted-foreground">
            {description}
          </p>
        ) : null}
      </div>
      {action ? <div className="shrink-0">{action}</div> : null}
    </header>
  );
}

export function ErrorAlert({
  message,
  onRetry,
}: {
  message: string;
  onRetry?: () => void;
}) {
  return (
    <Alert variant="destructive">
      <AlertTitle>Gagal memuat data</AlertTitle>
      <AlertDescription className="flex flex-col items-start gap-gutter-sm">
        <span>{message}</span>
        {onRetry ? (
          <Button variant="outline" size="sm" onClick={onRetry}>
            <RefreshCw aria-hidden />
            Coba lagi
          </Button>
        ) : null}
      </AlertDescription>
    </Alert>
  );
}

export function EmptyState({
  icon: Icon,
  title,
  description,
}: {
  icon: LucideIcon;
  title: string;
  description: string;
}) {
  return (
    <div className="flex flex-col items-center justify-center gap-gutter-sm p-gutter-xl text-center">
      <span className="flex size-11 items-center justify-center rounded-full bg-background text-muted-foreground">
        <Icon className="size-5" aria-hidden />
      </span>
      <p className="text-title-md text-foreground">{title}</p>
      <p className="text-body-sm text-muted-foreground">{description}</p>
    </div>
  );
}

/**
 * Page-based paging over the API's `page`/`limit` params. The list endpoints do
 * not return a total count, so `hasNext` is derived from a full page.
 */
export function Pagination({
  page,
  hasNext,
  pending,
  onPrev,
  onNext,
}: {
  page: number;
  hasNext: boolean;
  pending?: boolean;
  onPrev: () => void;
  onNext: () => void;
}) {
  const pill =
    "inline-flex min-h-8 items-center gap-gutter-xs rounded-full bg-muted px-gutter-md text-label-sm text-foreground transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70 disabled:pointer-events-none disabled:opacity-50";

  return (
    <div className="flex items-center justify-between gap-gutter-md border-t border-border/30 pt-gutter-md">
      <span className="text-body-sm text-muted-foreground tabular-nums">
        Halaman {page}
      </span>
      <div className="flex items-center gap-gutter-xs">
        <button
          type="button"
          onClick={onPrev}
          disabled={pending || page <= 1}
          className={pill}
        >
          <ChevronLeft className="size-4" aria-hidden />
          Sebelumnya
        </button>
        <button
          type="button"
          onClick={onNext}
          disabled={pending || !hasNext}
          className={pill}
        >
          Berikutnya
          <ChevronRight className="size-4" aria-hidden />
        </button>
      </div>
    </div>
  );
}

/** Status pills shared across the platform screens. */
export function TenantStatusBadge({ status }: { status: TenantStatus }) {
  return (
    <Pill tone={status === "ACTIVE" ? "tonal" : "error"}>
      {TENANT_STATUS_LABELS[status]}
    </Pill>
  );
}

export function AccountStatusBadge({ status }: { status: AccountStatus }) {
  return (
    <Pill tone={status === "ACTIVE" ? "tonal" : "neutral"}>
      {ACCOUNT_STATUS_LABELS[status]}
    </Pill>
  );
}

/** Human labels for the audited actions; unknown actions fall back to the raw id. */
export const AUDIT_ACTION_LABELS: Record<string, string> = {
  "tenant.created": "Tenant dibuat",
  "tenant.updated": "Tenant diperbarui",
  "tenant.status_changed": "Status tenant berubah",
  "platform.user.created": "Platform admin dibuat",
  "platform.merchant.created": "Akun merchant dibuat",
  "platform.merchant.status_changed": "Status akun merchant berubah",
  "platform.merchant.password_reset": "Password akun merchant direset",
  "platform.settings_updated": "Pengaturan platform diperbarui",
  "platform.logo.presigned": "Logo platform diunggah",
  "platform.logo.uploaded": "Logo platform diunggah",
  "member.created": "Anggota dibuat",
  "member.updated": "Anggota diperbarui",
  "outlet.created": "Outlet dibuat",
  "outlet.updated": "Outlet diperbarui",
};

export function auditActionLabel(action: string): string {
  return AUDIT_ACTION_LABELS[action] ?? action;
}

/** Muted meta line used in dense list rows. */
export function MetaText({
  children,
  className,
}: {
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <span
      className={cn(
        "text-body-sm text-muted-foreground tabular-nums",
        className,
      )}
    >
      {children}
    </span>
  );
}
