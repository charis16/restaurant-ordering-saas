"use client";

import { useEffect, useState } from "react";
import { RefreshCw, Store } from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { ApiError } from "@/lib/api/client";
import { fetchCurrentTenant, fetchOutlets } from "@/lib/api/merchant";
import {
  OUTLET_STATUS_LABELS,
  PERMISSION_LABELS,
  ROLE_LABELS,
  TENANT_STATUS_LABELS,
  type Outlet,
  type Tenant,
} from "@/lib/api/types";
import { formatDate } from "@/lib/format";

/**
 * Dashboard overview — the protected foundation later modules build on.
 * Covers the UI-UX.md §8 states: loading, empty, success, error + retry, and
 * permission denied.
 */

type OverviewData = { tenant: Tenant; outlets: Outlet[] };
type OverviewState =
  | { status: "ready"; data: OverviewData }
  | { status: "error"; message: string };

export default function DashboardOverviewPage() {
  const { user, membership, activeTenantId, can } = useSession();
  const canViewOutlets = can("outlet:view");

  // Bumping the token re-runs the request; it powers the error-state retry.
  const [reloadToken, setReloadToken] = useState(0);
  const scopeKey = `${activeTenantId ?? ""}|${canViewOutlets}|${reloadToken}`;

  // Results are tagged with the scope they belong to, so switching tenant shows
  // the loading state instead of the previous tenant's data.
  const [loaded, setLoaded] = useState<{
    key: string;
    state: OverviewState;
  } | null>(null);
  const state: OverviewState | { status: "loading" } =
    loaded?.key === scopeKey ? loaded.state : { status: "loading" };

  useEffect(() => {
    let cancelled = false;
    const key = scopeKey;

    void (async () => {
      try {
        const [tenant, outlets] = await Promise.all([
          fetchCurrentTenant(),
          canViewOutlets ? fetchOutlets() : Promise.resolve<Outlet[]>([]),
        ]);
        if (!cancelled) {
          setLoaded({
            key,
            state: { status: "ready", data: { tenant, outlets } },
          });
        }
      } catch (error) {
        if (!cancelled) {
          setLoaded({
            key,
            state: {
              status: "error",
              message:
                error instanceof ApiError
                  ? error.message
                  : "Data dashboard tidak dapat dimuat.",
            },
          });
        }
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [scopeKey, canViewOutlets]);

  if (!activeTenantId || !membership) {
    return <NoTenantState isPlatformAdmin={user?.isPlatformAdmin ?? false} />;
  }

  return (
    <div className="flex flex-col gap-6">
      <header className="flex flex-col gap-1">
        <h1 className="font-heading text-2xl font-semibold tracking-tight">
          Overview
        </h1>
        <p className="text-sm text-muted-foreground">
          Ringkasan tenant dan outlet yang dapat Anda akses.
        </p>
      </header>

      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <StatCard label="Tenant aktif" value={membership.tenantName}>
          <Badge
            variant={
              membership.tenantStatus === "ACTIVE" ? "secondary" : "destructive"
            }
          >
            {TENANT_STATUS_LABELS[membership.tenantStatus]}
          </Badge>
        </StatCard>

        <StatCard label="Peran Anda" value={ROLE_LABELS[membership.role]} />

        <StatCard
          label="Outlet"
          value={
            state.status === "ready" ? String(state.data.outlets.length) : "—"
          }
        />
      </div>

      <Card>
        <CardHeader>
          <CardTitle>Outlet</CardTitle>
        </CardHeader>
        <CardContent>
          {state.status === "loading" ? <OutletsSkeleton /> : null}
          {state.status === "error" ? (
            <ErrorState
              message={state.message}
              onRetry={() => setReloadToken((token) => token + 1)}
            />
          ) : null}
          {state.status === "ready" ? (
            <OutletsContent
              outlets={state.data.outlets}
              canViewOutlets={canViewOutlets}
            />
          ) : null}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Hak akses</CardTitle>
        </CardHeader>
        <CardContent>
          <ul className="flex flex-wrap gap-2">
            {membership.permissions.map((permission) => (
              <li key={permission}>
                <Badge variant="outline">{PERMISSION_LABELS[permission]}</Badge>
              </li>
            ))}
          </ul>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Modul berikutnya</CardTitle>
        </CardHeader>
        <CardContent className="text-sm text-muted-foreground">
          Orders, Menu, Tables &amp; QR, Outlets, Staff &amp; access, dan
          Settings dibangun pada fase berikutnya.
        </CardContent>
      </Card>
    </div>
  );
}

function StatCard({
  label,
  value,
  children,
}: {
  label: string;
  value: string;
  children?: React.ReactNode;
}) {
  return (
    <Card size="sm">
      <CardContent className="flex flex-col gap-1">
        <span className="text-xs font-medium tracking-wide text-muted-foreground uppercase">
          {label}
        </span>
        <span className="flex items-center gap-2">
          <span className="truncate text-lg font-semibold">{value}</span>
          {children}
        </span>
      </CardContent>
    </Card>
  );
}

function OutletsContent({
  outlets,
  canViewOutlets,
}: {
  outlets: Outlet[];
  canViewOutlets: boolean;
}) {
  if (!canViewOutlets) {
    return (
      <p className="text-sm text-muted-foreground" role="status">
        Anda tidak memiliki izin untuk melihat outlet.
      </p>
    );
  }

  if (outlets.length === 0) {
    return (
      <div className="flex flex-col items-start gap-1 rounded-lg border border-dashed p-6">
        <Store className="size-5 text-muted-foreground" aria-hidden />
        <p className="text-sm font-medium">Belum ada outlet</p>
        <p className="text-sm text-muted-foreground">
          Tambahkan outlet untuk mulai melayani pesanan.
        </p>
      </div>
    );
  }

  return (
    <ul className="flex flex-col divide-y">
      {outlets.map((outlet) => (
        <li
          key={outlet.id}
          className="flex items-center justify-between gap-3 py-3 first:pt-0 last:pb-0"
        >
          <span className="flex min-w-0 flex-col">
            <span className="truncate text-sm font-medium">{outlet.name}</span>
            <span className="truncate text-xs text-muted-foreground">
              {outlet.slug} · {outlet.timezone}
            </span>
          </span>
          <span className="flex shrink-0 items-center gap-2">
            <span className="hidden text-xs text-muted-foreground sm:inline">
              {formatDate(outlet.createdAt)}
            </span>
            <Badge
              variant={outlet.status === "ACTIVE" ? "secondary" : "outline"}
            >
              {OUTLET_STATUS_LABELS[outlet.status]}
            </Badge>
          </span>
        </li>
      ))}
    </ul>
  );
}

function ErrorState({
  message,
  onRetry,
}: {
  message: string;
  onRetry: () => void;
}) {
  return (
    <Alert variant="destructive">
      <AlertTitle>Gagal memuat data</AlertTitle>
      <AlertDescription className="flex flex-col items-start gap-3">
        <span>{message}</span>
        <Button variant="outline" size="sm" onClick={onRetry}>
          <RefreshCw aria-hidden />
          Coba lagi
        </Button>
      </AlertDescription>
    </Alert>
  );
}

function OutletsSkeleton() {
  return (
    <div className="flex flex-col gap-3">
      <Skeleton className="h-10 w-full" />
      <Skeleton className="h-10 w-full" />
    </div>
  );
}

function NoTenantState({ isPlatformAdmin }: { isPlatformAdmin: boolean }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>Tidak ada tenant aktif</CardTitle>
      </CardHeader>
      <CardContent className="text-sm text-muted-foreground">
        {isPlatformAdmin
          ? "Anda masuk sebagai platform admin tanpa keanggotaan tenant. Operasi tingkat platform dijalankan melalui API platform."
          : "Akun Anda belum terhubung ke tenant mana pun. Hubungi owner tenant untuk mendapatkan akses."}
      </CardContent>
    </Card>
  );
}
