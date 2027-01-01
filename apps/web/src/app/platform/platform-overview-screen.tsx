"use client";

import { useEffect, useState } from "react";
import {
  Building2,
  CircleSlash,
  ScrollText,
  Store,
  UsersRound,
} from "lucide-react";
import type { LucideIcon } from "lucide-react";

import { Skeleton } from "@/components/ui/skeleton";
import {
  EmptyState,
  ErrorAlert,
  PageHeader,
  auditActionLabel,
} from "@/components/platform/platform-ui";
import { ApiError } from "@/lib/api/client";
import { fetchPlatformOverview } from "@/lib/api/platform";
import type { PlatformOverview } from "@/lib/api/types";
import { formatDateTime } from "@/lib/format";

/**
 * Platform Admin overview: real platform statistics plus the most recent tenant
 * lifecycle and merchant-management activity (§2). Every number comes from the
 * API, never a hardcoded value.
 */
export default function PlatformOverviewScreen() {
  const [reloadToken, setReloadToken] = useState(0);

  // Tagged result keyed by retry, so a retry shows the loading state instead of
  // the previous statistics and no state is set synchronously in an effect.
  const scopeKey = String(reloadToken);
  const [loaded, setLoaded] = useState<{
    key: string;
    data: PlatformOverview;
  } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const data = loaded?.key === scopeKey ? loaded.data : null;
  const loading = data === null && error === null;

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const result = await fetchPlatformOverview();
        if (cancelled) return;
        setLoaded({ key: scopeKey, data: result });
        setError(null);
      } catch (cause) {
        if (cancelled) return;
        setError(
          cause instanceof ApiError
            ? cause.message
            : "Data platform tidak dapat dimuat.",
        );
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [scopeKey]);

  return (
    <>
      <PageHeader
        title="Overview"
        description="Ringkasan platform: tenant, akun merchant, dan aktivitas terbaru."
      />

      {loading ? <StatsSkeleton /> : null}

      {error ? (
        <ErrorAlert
          message={error}
          onRetry={() => setReloadToken((token) => token + 1)}
        />
      ) : null}

      {data ? (
        <section
          aria-label="Statistik Platform"
          className="grid grid-cols-1 gap-gutter-md sm:grid-cols-2 lg:grid-cols-3"
        >
          <StatCard
            icon={Building2}
            label="Total tenant"
            value={data.stats.totalTenants}
          />
          <StatCard
            icon={Building2}
            label="Tenant aktif"
            value={data.stats.activeTenants}
          />
          <StatCard
            icon={CircleSlash}
            label="Tenant ditangguhkan"
            value={data.stats.suspendedTenants}
          />
          <StatCard
            icon={UsersRound}
            label="Total akun merchant"
            value={data.stats.totalMerchantUsers}
          />
          <StatCard
            icon={Store}
            label="Total outlet"
            value={data.stats.totalOutlets}
          />
        </section>
      ) : null}

      <section
        aria-label="Aktivitas Tenant Terbaru"
        className="flex flex-col gap-gutter-md rounded-md bg-card p-gutter-lg shadow-sm"
      >
        <h2 className="text-headline-md text-foreground">
          Aktivitas tenant terbaru
        </h2>

        {loading ? <ActivitySkeleton /> : null}
        {data ? (
          data.recentActivity.length === 0 ? (
            <EmptyState
              icon={ScrollText}
              title="Belum ada aktivitas"
              description="Aktivitas tenant dan akun merchant akan tampil di sini."
            />
          ) : (
            <ul className="divide-y divide-border/40">
              {data.recentActivity.map((entry) => (
                <li
                  key={entry.id}
                  className="flex items-center justify-between gap-gutter-md py-gutter-sm first:pt-0 last:pb-0"
                >
                  <span className="flex min-w-0 flex-col gap-gutter-xs">
                    <span className="truncate text-title-md text-foreground">
                      {auditActionLabel(entry.action)}
                    </span>
                    <span className="truncate text-body-sm text-muted-foreground">
                      {entry.tenantName || "—"}
                      {entry.actorEmail ? ` · ${entry.actorEmail}` : ""}
                    </span>
                  </span>
                  <span className="shrink-0 text-body-sm text-muted-foreground tabular-nums">
                    {formatDateTime(entry.createdAt)}
                  </span>
                </li>
              ))}
            </ul>
          )
        ) : null}
      </section>
    </>
  );
}

function StatCard({
  icon: Icon,
  label,
  value,
}: {
  icon: LucideIcon;
  label: string;
  value: number;
}) {
  return (
    <div className="flex items-center gap-gutter-md rounded-md bg-card p-gutter-lg shadow-sm">
      <span className="flex size-10 shrink-0 items-center justify-center rounded-md bg-background text-muted-foreground">
        <Icon className="size-5" aria-hidden />
      </span>
      <span className="flex min-w-0 flex-col gap-gutter-xs">
        <span className="truncate text-body-sm text-muted-foreground">
          {label}
        </span>
        <span className="text-headline-lg text-foreground tabular-nums">
          {value}
        </span>
      </span>
    </div>
  );
}

function StatsSkeleton() {
  return (
    <div className="grid grid-cols-1 gap-gutter-md sm:grid-cols-2 lg:grid-cols-3">
      {Array.from({ length: 5 }, (_, index) => (
        <Skeleton key={index} className="h-18 w-full rounded-md" />
      ))}
    </div>
  );
}

function ActivitySkeleton() {
  return (
    <div className="flex flex-col gap-gutter-md">
      <Skeleton className="h-9 w-full rounded-md" />
      <Skeleton className="h-9 w-full rounded-md" />
      <Skeleton className="h-9 w-full rounded-md" />
    </div>
  );
}
