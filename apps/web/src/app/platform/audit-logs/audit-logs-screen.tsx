"use client";

import { useEffect, useState } from "react";
import { ScrollText } from "lucide-react";

import { Skeleton } from "@/components/ui/skeleton";
import {
  EmptyState,
  ErrorAlert,
  PageHeader,
  Pagination,
  auditActionLabel,
} from "@/components/platform/platform-ui";
import { ApiError } from "@/lib/api/client";
import { PLATFORM_PAGE_SIZE, fetchAuditLogs } from "@/lib/api/platform";
import type { AuditEntry } from "@/lib/api/types";
import { formatDateTime } from "@/lib/format";

/**
 * Platform-wide audit log (§2 navigation), newest first. Entries are already
 * redacted at write time, so no secret ever reaches this screen.
 */
export default function AuditLogsScreen() {
  const [page, setPage] = useState(1);
  const [reloadToken, setReloadToken] = useState(0);

  // Tagged result keyed by page/retry, so a page change shows the loading state
  // instead of the previous page and no state is set synchronously in an effect.
  const scopeKey = `${page}|${reloadToken}`;
  const [loaded, setLoaded] = useState<{
    key: string;
    entries: AuditEntry[];
  } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const entries = loaded?.key === scopeKey ? loaded.entries : null;

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const list = await fetchAuditLogs({ page });
        if (cancelled) return;
        setLoaded({ key: scopeKey, entries: list });
        setError(null);
      } catch (cause) {
        if (cancelled) return;
        setError(
          cause instanceof ApiError
            ? cause.message
            : "Audit log tidak dapat dimuat.",
        );
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [page, scopeKey]);

  const loading = entries === null && error === null;

  return (
    <>
      <PageHeader
        title="Audit Log"
        description="Riwayat tindakan tingkat platform, terbaru lebih dahulu."
      />

      <section
        aria-label="Riwayat Audit"
        className="flex flex-col gap-gutter-md rounded-md bg-card p-gutter-lg shadow-sm"
      >
        {loading ? (
          <ListSkeleton />
        ) : error ? (
          <ErrorAlert
            message={error}
            onRetry={() => setReloadToken((token) => token + 1)}
          />
        ) : entries && entries.length === 0 ? (
          <EmptyState
            icon={ScrollText}
            title={
              page > 1 ? "Tidak ada catatan di halaman ini" : "Belum ada audit"
            }
            description="Tindakan platform dan tenant akan tercatat di sini."
          />
        ) : entries ? (
          <ul className="flex flex-col divide-y divide-border/40">
            {entries.map((entry) => (
              <li
                key={entry.id}
                className="flex items-start justify-between gap-gutter-md py-gutter-md first:pt-0 last:pb-0"
              >
                <span className="flex min-w-0 flex-col gap-gutter-xs">
                  <span className="truncate text-title-md text-foreground">
                    {auditActionLabel(entry.action)}
                  </span>
                  <span className="truncate text-body-sm text-muted-foreground">
                    {entry.tenantName || "Platform"}
                    {entry.actorEmail ? ` · ${entry.actorEmail}` : ""}
                  </span>
                </span>
                <span className="shrink-0 text-body-sm text-muted-foreground tabular-nums">
                  {formatDateTime(entry.createdAt)}
                </span>
              </li>
            ))}
          </ul>
        ) : null}

        {entries && (entries.length > 0 || page > 1) ? (
          <Pagination
            page={page}
            hasNext={entries.length === PLATFORM_PAGE_SIZE}
            onPrev={() => setPage((value) => Math.max(1, value - 1))}
            onNext={() => setPage((value) => value + 1)}
          />
        ) : null}
      </section>
    </>
  );
}

function ListSkeleton() {
  return (
    <div className="flex flex-col gap-gutter-md">
      <Skeleton className="h-12 w-full rounded-md" />
      <Skeleton className="h-12 w-full rounded-md" />
      <Skeleton className="h-12 w-full rounded-md" />
      <Skeleton className="h-12 w-full rounded-md" />
    </div>
  );
}
