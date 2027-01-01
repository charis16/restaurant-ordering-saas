"use client";

import { useEffect, useState } from "react";
import { CalendarRange, RefreshCw, Store } from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { ApiError } from "@/lib/api/client";
import { fetchSalesReport } from "@/lib/api/merchant";
import {
  SUB_ORDER_STATUS_LABELS,
  type SalesReport,
  type SalesReportFilter,
  type SubOrderStatus,
} from "@/lib/api/types";
import { formatCurrency } from "@/lib/format";

/**
 * Merchant sales reporting (API.md §4). The API is the only source of numbers —
 * nothing here is mocked. The aggregation rules the labels spell out:
 * customer transactions and GOV come from parent orders (counted once, only for
 * orders wholly within the caller's authorized outlets), outlet sales come from
 * sub-order subtotals, paid/unpaid come from the parent-level cash collection,
 * and the fulfillment breakdown counts sub-orders. Tenant and outlet scope are
 * enforced on the server; an unauthorized outlet is never returned (ADR-025/
 * ADR-026/ADR-028/ADR-043).
 *
 * The reporting window is half-open on the parent order's created_at: the range
 * picker sends an inclusive start-of-day and an exclusive start-of-next-day, so
 * a boundary order lands in exactly one period. Dates are read in the device's
 * timezone, which matches the merchant operating in Indonesia.
 */

type DateRange = { from: string; to: string };
type ReportState =
  { status: "ready"; data: SalesReport } | { status: "error"; message: string };

const RANGE_ERROR = "Tanggal mulai tidak boleh setelah tanggal akhir.";

/** Fulfillment buckets in lifecycle order, so the list never reshuffles. */
const STATUS_ORDER: SubOrderStatus[] = [
  "PENDING_CONFIRMATION",
  "CONFIRMED",
  "PREPARING",
  "READY",
  "COMPLETED",
  "REJECTED",
  "CANCELLED",
];

function messageOf(cause: unknown, fallback: string): string {
  return cause instanceof ApiError ? cause.message : fallback;
}

/** `YYYY-MM-DD` in local time, the format `<input type="date">` reads. */
function toDateInput(date: Date): string {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${year}-${month}-${day}`;
}

function lastDays(back: number): DateRange {
  const today = new Date();
  const start = new Date(today);
  start.setDate(start.getDate() - back);
  return { from: toDateInput(start), to: toDateInput(today) };
}

function monthToDate(): DateRange {
  const today = new Date();
  return {
    from: toDateInput(new Date(today.getFullYear(), today.getMonth(), 1)),
    to: toDateInput(today),
  };
}

const PRESETS: { label: string; range: () => DateRange }[] = [
  { label: "7 hari terakhir", range: () => lastDays(6) },
  { label: "30 hari terakhir", range: () => lastDays(29) },
  { label: "Bulan ini", range: monthToDate },
  { label: "Semua periode", range: () => ({ from: "", to: "" }) },
];

/** Inclusive start of `date`, and the exclusive start of the next day. */
function dayStart(date: string): string {
  return new Date(`${date}T00:00:00`).toISOString();
}

function nextDayStart(date: string): string {
  const next = new Date(`${date}T00:00:00`);
  next.setDate(next.getDate() + 1);
  return next.toISOString();
}

function rangeFilter(from: string, to: string): SalesReportFilter {
  const filter: SalesReportFilter = {};
  if (from) filter.from = dayStart(from);
  if (to) filter.to = nextDayStart(to);
  return filter;
}

export default function ReportsScreen() {
  const { activeTenantId, membership, can } = useSession();
  const canView = can("order:view");

  const [range, setRange] = useState<DateRange>(() => lastDays(6));
  const [reloadToken, setReloadToken] = useState(0);

  const { from, to } = range;
  const invalidRange = from !== "" && to !== "" && from > to;
  const scopeKey = `${activeTenantId ?? ""}|${from}|${to}|${reloadToken}`;

  // Results are tagged with the scope they belong to, so changing tenant or the
  // date range shows the loading state instead of the previous figures.
  const [loaded, setLoaded] = useState<{
    key: string;
    state: ReportState;
  } | null>(null);
  const state: ReportState | { status: "loading" } =
    loaded?.key === scopeKey ? loaded.state : { status: "loading" };

  useEffect(() => {
    if (!activeTenantId || !canView) return;
    if (from !== "" && to !== "" && from > to) return;

    let cancelled = false;
    const key = scopeKey;

    void (async () => {
      try {
        const data = await fetchSalesReport(rangeFilter(from, to));
        if (!cancelled) setLoaded({ key, state: { status: "ready", data } });
      } catch (cause) {
        if (!cancelled) {
          setLoaded({
            key,
            state: {
              status: "error",
              message: messageOf(cause, "Laporan tidak dapat dimuat."),
            },
          });
        }
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [scopeKey, activeTenantId, canView, from, to]);

  if (!activeTenantId || !membership) {
    return (
      <section className="flex flex-col gap-gutter-sm">
        <h2 className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase">
          Tidak ada tenant aktif
        </h2>
        <p className="rounded-md bg-card p-gutter-lg text-body-md text-muted-foreground shadow-sm">
          Akun Anda belum terhubung ke tenant mana pun. Hubungi owner tenant
          untuk mendapatkan akses.
        </p>
      </section>
    );
  }

  if (!canView) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>Akses laporan diperlukan</CardTitle>
        </CardHeader>
        <CardContent className="text-sm text-muted-foreground">
          Peran Anda tidak memiliki izin untuk melihat laporan penjualan.
        </CardContent>
      </Card>
    );
  }

  return (
    <>
      <section
        aria-label="Judul Halaman"
        className="flex flex-col gap-gutter-xs"
      >
        <h1 className="text-display-lg-mobile text-balance text-foreground lg:text-display-lg">
          Reports
        </h1>
        <p className="text-body-md text-pretty text-muted-foreground">
          Ringkasan penjualan tenant {membership.tenantName}. Nilai transaksi
          pelanggan dihitung dari order induk, penjualan outlet dari subtotal
          sub-order restoran.
        </p>
      </section>

      <PeriodCard range={range} invalid={invalidRange} onChange={setRange} />

      {invalidRange ? null : (
        <>
          {state.status === "loading" ? <ReportSkeleton /> : null}

          {state.status === "error" ? (
            <Alert variant="destructive">
              <AlertTitle>Gagal memuat laporan</AlertTitle>
              <AlertDescription className="flex flex-col items-start gap-3">
                <span>{state.message}</span>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => setReloadToken((token) => token + 1)}
                >
                  <RefreshCw aria-hidden />
                  Coba lagi
                </Button>
              </AlertDescription>
            </Alert>
          ) : null}

          {state.status === "ready" ? (
            <ReportContent report={state.data} />
          ) : null}
        </>
      )}
    </>
  );
}

function PeriodCard({
  range,
  invalid,
  onChange,
}: {
  range: DateRange;
  invalid: boolean;
  onChange: (next: DateRange) => void;
}) {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-gutter-sm">
          <CalendarRange className="size-4 text-muted-foreground" aria-hidden />
          Periode
        </CardTitle>
        <CardDescription>
          Tanggal dibaca pada zona waktu perangkat Anda. Tanggal akhir mencakup
          seluruh hari tersebut.
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-gutter-md">
        <div className="grid grid-cols-1 gap-gutter-md sm:grid-cols-2">
          <div className="flex flex-col gap-gutter-xs">
            <Label htmlFor="report-from">Dari</Label>
            <Input
              id="report-from"
              type="date"
              value={range.from}
              max={range.to || undefined}
              onChange={(event) =>
                onChange({ ...range, from: event.target.value })
              }
            />
          </div>

          <div className="flex flex-col gap-gutter-xs">
            <Label htmlFor="report-to">Sampai</Label>
            <Input
              id="report-to"
              type="date"
              value={range.to}
              min={range.from || undefined}
              onChange={(event) =>
                onChange({ ...range, to: event.target.value })
              }
            />
          </div>
        </div>

        <div className="flex flex-wrap gap-gutter-sm">
          {PRESETS.map((preset) => (
            <Button
              key={preset.label}
              type="button"
              variant="outline"
              size="sm"
              className="rounded-full"
              onClick={() => onChange(preset.range())}
            >
              {preset.label}
            </Button>
          ))}
        </div>

        {invalid ? (
          <p className="text-body-sm text-destructive">{RANGE_ERROR}</p>
        ) : null}
      </CardContent>
    </Card>
  );
}

function ReportContent({ report }: { report: SalesReport }) {
  const { totals } = report;
  const breakdown = [...report.statusBreakdown].sort(
    (a, b) => STATUS_ORDER.indexOf(a.status) - STATUS_ORDER.indexOf(b.status),
  );
  const outlets = [...report.outlets].sort(
    (a, b) => b.salesAmount - a.salesAmount,
  );

  return (
    <>
      <section
        aria-label="Ringkasan Penjualan"
        className="grid grid-cols-1 items-stretch gap-gutter-lg sm:grid-cols-2 xl:grid-cols-4"
      >
        <StatCard
          label="Total transaksi"
          value={String(totals.orderCount)}
          helper="Order induk (pelanggan)"
        />
        <StatCard
          label="Nilai pesanan (GOV)"
          value={formatCurrency(totals.grossOrderValue)}
          helper="Total order induk"
        />
        <StatCard
          label="Sudah dibayar"
          value={formatCurrency(totals.paidAmount)}
          helper="Pembayaran kasir"
        />
        <StatCard
          label="Belum dibayar"
          value={formatCurrency(totals.unpaidAmount)}
          helper="Pembayaran kasir"
        />
      </section>

      <p className="px-gutter-xs text-body-sm text-pretty text-muted-foreground">
        {totals.subOrderCount} sub-order restoran pada periode ini. Sudah
        dibayar + belum dibayar = nilai pesanan (GOV); alokasi pembayaran per
        restoran belum tersedia.
      </p>

      <Card>
        <CardHeader>
          <CardTitle>Status pesanan restoran</CardTitle>
          <CardDescription>
            Dihitung dari sub-order restoran, bukan order induk.
          </CardDescription>
        </CardHeader>
        <CardContent>
          {breakdown.length === 0 ? (
            <EmptyNote text="Belum ada sub-order pada periode ini." />
          ) : (
            <ul className="flex flex-col gap-gutter-md">
              {breakdown.map((bucket) => (
                <li key={bucket.status} className="flex flex-col gap-gutter-xs">
                  <div className="flex items-center justify-between gap-gutter-md">
                    <span className="text-body-md text-foreground">
                      {SUB_ORDER_STATUS_LABELS[bucket.status] ?? bucket.status}
                    </span>
                    <span className="text-body-md text-muted-foreground tabular-nums">
                      {bucket.count}
                    </span>
                  </div>
                  <div className="h-2 overflow-hidden rounded-full bg-muted">
                    <div
                      className="h-full rounded-full bg-primary"
                      style={{
                        width: `${totals.subOrderCount > 0 ? (bucket.count / totals.subOrderCount) * 100 : 0}%`,
                      }}
                    />
                  </div>
                </li>
              ))}
            </ul>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-gutter-sm">
            <Store className="size-4 text-muted-foreground" aria-hidden />
            Penjualan per outlet
          </CardTitle>
          <CardDescription>
            Subtotal sub-order restoran, bukan total order induk. Hanya outlet
            yang dapat Anda akses.
          </CardDescription>
        </CardHeader>
        <CardContent className="px-0">
          {outlets.length === 0 ? (
            <div className="px-gutter-md">
              <EmptyNote text="Belum ada penjualan outlet pada periode ini." />
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[32rem] border-collapse text-left">
                <thead>
                  <tr className="border-b border-border/40 text-label-sm tracking-wide text-muted-foreground uppercase">
                    <th className="px-gutter-md py-gutter-sm font-normal">
                      Outlet
                    </th>
                    <th className="px-gutter-md py-gutter-sm text-right font-normal">
                      Order induk
                    </th>
                    <th className="px-gutter-md py-gutter-sm text-right font-normal">
                      Sub-order
                    </th>
                    <th className="px-gutter-md py-gutter-sm text-right font-normal">
                      Penjualan
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border/40">
                  {outlets.map((outlet) => (
                    <tr key={outlet.outletId}>
                      <td className="px-gutter-md py-gutter-md text-body-md text-foreground">
                        {outlet.outletName}
                      </td>
                      <td className="px-gutter-md py-gutter-md text-right text-body-md text-foreground tabular-nums">
                        {outlet.orderCount}
                      </td>
                      <td className="px-gutter-md py-gutter-md text-right text-body-md text-foreground tabular-nums">
                        {outlet.subOrderCount}
                      </td>
                      <td className="px-gutter-md py-gutter-md text-right text-body-md text-foreground tabular-nums">
                        {formatCurrency(outlet.salesAmount)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>
    </>
  );
}

function StatCard({
  label,
  value,
  helper,
}: {
  label: string;
  value: string;
  helper: string;
}) {
  return (
    <div className="flex h-full flex-col justify-between gap-gutter-sm rounded-md bg-card p-gutter-lg shadow-sm">
      <span className="text-label-sm tracking-wide text-muted-foreground uppercase">
        {label}
      </span>
      <div className="flex flex-col gap-gutter-xs">
        <span className="text-headline-lg text-foreground tabular-nums">
          {value}
        </span>
        <span className="text-body-sm text-muted-foreground">{helper}</span>
      </div>
    </div>
  );
}

function EmptyNote({ text }: { text: string }) {
  return (
    <p
      className="py-gutter-md text-body-md text-muted-foreground"
      role="status"
    >
      {text}
    </p>
  );
}

function ReportSkeleton() {
  return (
    <>
      <div className="grid grid-cols-1 gap-gutter-lg sm:grid-cols-2 xl:grid-cols-4">
        {[0, 1, 2, 3].map((index) => (
          <Skeleton key={index} className="h-24 w-full rounded-md" />
        ))}
      </div>
      <Skeleton className="h-40 w-full rounded-md" />
      <Skeleton className="h-40 w-full rounded-md" />
    </>
  );
}
