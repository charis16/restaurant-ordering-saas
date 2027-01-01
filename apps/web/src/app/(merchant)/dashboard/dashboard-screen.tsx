"use client";

import { useEffect, useId, useState } from "react";
import Link from "next/link";
import { AnimatePresence, motion } from "motion/react";
import {
  ArrowRight,
  Banknote,
  ReceiptText,
  RefreshCw,
  Wallet,
} from "lucide-react";
import type { LucideIcon } from "lucide-react";

import { useSession } from "@/components/auth/session-provider";
import {
  AnimatedNumber,
  ENTER_EASE,
  fadeSlideUp,
  fadeSlideUpGroup,
  growFromBottom,
  growFromLeft,
  popIn,
  staggerGroup,
} from "@/components/dashboard/motion";
import { Pill } from "@/components/dashboard/pill";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { ApiError } from "@/lib/api/client";
import { fetchReportsOverview } from "@/lib/api/merchant";
import {
  REPORT_PAYMENT_METHOD_LABELS,
  type CounterPaymentMethod,
  type ReportsOverview,
  type ReportsOverviewDay,
  type ReportsOverviewHour,
  type SalesReportFilter,
  type SubOrderStatus,
} from "@/lib/api/types";
import { formatCurrency } from "@/lib/format";
import { cn } from "@/lib/utils";

/**
 * Dashboard overview — the merchant's landing screen, following the approved
 * Stitch redesign (`screens/merchant-overview-redesign` for the owner and
 * `screens/merchant-overview-staff` for everyone else).
 *
 * Owner and Manager read the revenue variant: today's takings, the average
 * basket, the 7-day trend in rupiah, the money by collection method and what
 * each best seller earned. Staff read the operational variant instead — the
 * same screen with every nominal dropped, because a shift lead reconciles the
 * queue, the kitchen and the till without seeing the tenant's revenue
 * (ADR-025 #6: amounts are the owner's).
 *
 * Every figure comes from `GET /merchant/reports/overview`; nothing is mocked.
 * Two windows are read at once: the rolling 7 days that the chart always plots,
 * and the period the owner picks for the breakdown panels. The API buckets days
 * and hours in the outlet's own timezone, so the chart axis is built from that
 * timezone rather than the device's.
 */

type Period = "today" | "week";

const PERIOD_LABELS: Record<Period, string> = {
  today: "Hari Ini",
  week: "7 Hari Terakhir",
};

/**
 * The service sessions the rush-hours panel groups local hours into. Every hour
 * of the day belongs to exactly one session, so an early or late order is still
 * counted rather than silently dropped.
 */
const SESSIONS = [
  { label: "Pagi", window: "00:00–11:00", from: 0, to: 10 },
  { label: "Siang", window: "11:00–15:00", from: 11, to: 14 },
  { label: "Sore & Malam", window: "15:00–24:00", from: 15, to: 23 },
];

/** Collected-money bar colours, matching the redesign's method legend. */
const METHOD_BARS: Record<CounterPaymentMethod, string> = {
  QRIS: "bg-primary",
  CASH: "bg-success",
  EDC: "bg-warning",
};

/** Sub-orders still being worked on, anywhere between confirmation and serving. */
const IN_PROGRESS: SubOrderStatus[] = [
  "PENDING_CONFIRMATION",
  "CONFIRMED",
  "PREPARING",
  "READY",
];

/** Sub-orders the kitchen still holds: being cooked, or plated and waiting. */
const IN_KITCHEN: SubOrderStatus[] = ["PREPARING", "READY"];

const ICON_TONES = {
  primary: "bg-primary-container text-on-primary-container",
  secondary: "bg-secondary text-primary",
  success: "bg-success-container text-on-success-container",
} as const;

type IconTone = keyof typeof ICON_TONES;

/** Seconds between the chart's bars as they grow in. */
const BAR_STAGGER = 0.05;

/** A counted figure and the unit the card writes after it. */
const counted =
  (unit: string) =>
  (value: number): string =>
    `${Math.round(value)} ${unit}`;

/** Shares read as whole percents, the way the cards already write them. */
const sharePercent = (value: number): string => `${Math.round(value)}%`;

/**
 * Every card enters the same way and leans forward under the pointer. The
 * variants carry their own transition for the entrance; this only tunes the
 * hover response, which has none of its own.
 */
const cardHover = {
  whileHover: { y: -4 },
  transition: { duration: 0.2, ease: ENTER_EASE },
};

type OverviewData = {
  today: ReportsOverview;
  week: ReportsOverview;
  /** The 7 days before `week`, so the weekly card can show its own growth. */
  prevWeek: ReportsOverview;
};
type OverviewState =
  | { status: "ready"; data: OverviewData }
  | { status: "error"; message: string };

// --- Window helpers ---------------------------------------------------------
//
// The reporting window is half-open on the parent order's created_at, so the
// screen sends an inclusive start-of-day and an exclusive start-of-next-day
// (the same contract the Reports screen uses). Dates are read on the device,
// which for an Indonesian merchant matches the outlet's own day.

function toDateInput(date: Date): string {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${year}-${month}-${day}`;
}

/** `YYYY-MM-DD` for the day `back` days before today, in device-local time. */
function daysAgo(back: number): string {
  const date = new Date();
  date.setDate(date.getDate() - back);
  return toDateInput(date);
}

function windowFilter(from: string, to: string): SalesReportFilter {
  const start = new Date(`${from}T00:00:00`).toISOString();
  const end = new Date(`${to}T00:00:00`);
  end.setDate(end.getDate() + 1);
  return { from: start, to: end.toISOString() };
}

/** The calendar date inside the outlet's timezone — the key the API buckets by. */
function localDate(zone: string, date: Date): string {
  return new Intl.DateTimeFormat("en-CA", {
    timeZone: zone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(date);
}

/**
 * The last seven local days, oldest first, with days that saw no order filled in
 * as zeros so the chart always draws seven columns.
 */
function lastSevenDays(overview: ReportsOverview): ReportsOverviewDay[] {
  const byDate = new Map(overview.daily.map((day) => [day.date, day]));
  const days: ReportsOverviewDay[] = [];

  for (let offset = 6; offset >= 0; offset -= 1) {
    const at = new Date();
    at.setDate(at.getDate() - offset);
    const date = localDate(overview.timezone, at);
    days.push(byDate.get(date) ?? { date, orderCount: 0, grossOrderValue: 0 });
  }

  return days;
}

const SHORT_DATE = new Intl.DateTimeFormat("id-ID", {
  weekday: "short",
  day: "numeric",
  month: "short",
});

const WEEKDAY = new Intl.DateTimeFormat("id-ID", { weekday: "short" });

/** Dates arrive as plain `YYYY-MM-DD`, so they are read at noon to stay in-day. */
function shortDate(date: string): string {
  return SHORT_DATE.format(new Date(`${date}T12:00:00`));
}

function weekday(date: string): string {
  return WEEKDAY.format(new Date(`${date}T12:00:00`));
}

/**
 * The busiest local hour on one day, written as the hour-long window it spans.
 * The API buckets by hour, so that is the finest rush the data can name; a day
 * with no order has no rush to report.
 */
function rushWindow(
  hourly: ReportsOverviewHour[],
  date: string | undefined,
): string | null {
  if (!date) return null;

  const peak = hourly
    .filter((row) => row.date === date)
    .reduce<ReportsOverviewHour | null>(
      (busiest, row) =>
        !busiest || row.orderCount > busiest.orderCount ? row : busiest,
      null,
    );
  if (!peak || peak.orderCount === 0) return null;

  const pad = (hour: number) => String(hour).padStart(2, "0");
  return `${pad(peak.hour)}:00–${pad(peak.hour + 1)}:00`;
}

function statusCount(
  overview: ReportsOverview,
  statuses: SubOrderStatus[],
): number {
  return overview.statusBreakdown.reduce(
    (total, row) => (statuses.includes(row.status) ? total + row.count : total),
    0,
  );
}

// --- Screen -----------------------------------------------------------------

export default function DashboardOverviewPage() {
  const { user, membership, activeTenantId, can } = useSession();
  const canView = can("order:view");
  const showsRevenue =
    membership?.role === "OWNER" || membership?.role === "MANAGER";

  const [period, setPeriod] = useState<Period>("today");

  // Bumping the token re-runs the request; it powers the error-state retry.
  const [reloadToken, setReloadToken] = useState(0);
  const scopeKey = `${activeTenantId ?? ""}|${reloadToken}`;

  // Results are tagged with the scope they belong to, so switching tenant shows
  // the loading state instead of the previous tenant's figures.
  const [loaded, setLoaded] = useState<{
    key: string;
    state: OverviewState;
  } | null>(null);
  const state: OverviewState | { status: "loading" } =
    loaded?.key === scopeKey ? loaded.state : { status: "loading" };

  useEffect(() => {
    if (!activeTenantId || !canView) return;

    let cancelled = false;
    const key = scopeKey;

    void (async () => {
      try {
        const [today, week, prevWeek] = await Promise.all([
          fetchReportsOverview(windowFilter(daysAgo(0), daysAgo(0))),
          fetchReportsOverview(windowFilter(daysAgo(6), daysAgo(0))),
          fetchReportsOverview(windowFilter(daysAgo(13), daysAgo(7))),
        ]);
        if (!cancelled) {
          setLoaded({
            key,
            state: { status: "ready", data: { today, week, prevWeek } },
          });
        }
      } catch (cause) {
        if (!cancelled) {
          setLoaded({
            key,
            state: {
              status: "error",
              message:
                cause instanceof ApiError
                  ? cause.message
                  : "Ringkasan tidak dapat dimuat.",
            },
          });
        }
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [scopeKey, activeTenantId, canView]);

  if (!activeTenantId || !membership) {
    return <NoTenantState isPlatformAdmin={user?.isPlatformAdmin ?? false} />;
  }

  if (!canView) {
    return (
      <section
        aria-label="Akses overview diperlukan"
        className="flex flex-col gap-gutter-sm"
      >
        <h2 className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase">
          Akses overview diperlukan
        </h2>
        <p className="rounded-md bg-card p-gutter-lg text-body-md text-muted-foreground shadow-sm">
          Peran Anda tidak memiliki izin untuk melihat ringkasan penjualan.
        </p>
      </section>
    );
  }

  // Staff always read the shift, so the period switch never applies to them.
  const selectedPeriod: Period = showsRevenue ? period : "today";

  return (
    <>
      <motion.section
        aria-label="Judul Halaman"
        variants={fadeSlideUp}
        initial="hidden"
        animate="visible"
        className="flex flex-col gap-gutter-md sm:flex-row sm:items-end sm:justify-between"
      >
        <div className="flex flex-col gap-gutter-xs">
          <h1 className="text-display-lg-mobile text-balance text-foreground lg:text-display-lg">
            {showsRevenue ? "Overview Penjualan" : "Overview Shift Hari Ini"}
          </h1>
          <p className="text-body-md text-pretty text-muted-foreground">
            {showsRevenue
              ? "Pantau performa penjualan hari ini dan tren 7 hari terakhir."
              : "Pantau antrean pesanan, transaksi shift, dan menu terlaris hari ini."}
          </p>
        </div>

        {showsRevenue ? (
          <Toggle
            label="Filter periode rincian"
            value={selectedPeriod}
            options={[
              { value: "today", label: PERIOD_LABELS.today },
              { value: "week", label: PERIOD_LABELS.week },
            ]}
            onChange={setPeriod}
            className="w-full sm:w-auto"
          />
        ) : null}
      </motion.section>

      {state.status === "loading" ? <OverviewSkeleton /> : null}

      {state.status === "error" ? (
        <Alert variant="destructive">
          <AlertTitle>Gagal memuat ringkasan</AlertTitle>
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
        <OverviewContent
          data={state.data}
          period={selectedPeriod}
          showsRevenue={showsRevenue}
        />
      ) : null}
    </>
  );
}

function OverviewContent({
  data,
  period,
  showsRevenue,
}: {
  data: OverviewData;
  period: Period;
  showsRevenue: boolean;
}) {
  const days = lastSevenDays(data.week);
  const { today } = data;
  const periodData = period === "week" ? data.week : data.today;

  const completed = statusCount(today, ["COMPLETED"]);
  const inProgress = statusCount(today, IN_PROGRESS);
  const inKitchen = statusCount(today, IN_KITCHEN);
  const preparing = statusCount(today, ["PREPARING"]);
  const ready = statusCount(today, ["READY"]);
  const awaitingCashier = statusCount(today, ["PENDING_CONFIRMATION"]);
  const cashTransactions =
    periodData.paymentMethods.find((method) => method.method === "CASH")
      ?.count ?? 0;

  const todayRevenue = today.totals.grossOrderValue;
  // `days` is oldest-first, so the second-to-last entry is yesterday.
  const yesterdayRevenue = days[days.length - 2]?.grossOrderValue ?? 0;

  return (
    /* The dashboard's sections arrive in reading order; `contents` keeps them
       the page column's own flex items, so the shell's gap is untouched. */
    <motion.div
      variants={staggerGroup(0.09)}
      initial="hidden"
      animate="visible"
      className="contents"
    >
      <motion.section
        aria-label="Metrik Utama"
        variants={fadeSlideUpGroup()}
        className="grid grid-cols-2 items-stretch gap-gutter-md xl:grid-cols-4"
      >
        {showsRevenue ? (
          <>
            <KpiCard
              label="Hari Ini"
              value={todayRevenue}
              format={formatCurrency}
              helper={`Kemarin: ${formatCurrency(yesterdayRevenue)}`}
              badge={growthBadge(todayRevenue, yesterdayRevenue)}
              icon={Banknote}
              iconTone="primary"
            />
            <KpiCard
              label="Pesanan"
              value={today.totals.orderCount}
              format={counted("pesanan")}
              helper={`${completed} selesai · ${inProgress} proses`}
              icon={ReceiptText}
              iconTone="primary"
            />
            <KpiCard
              label="Rata-rata"
              value={periodData.totals.averageOrderValue}
              format={formatCurrency}
              helper={
                period === "week"
                  ? "Rata-rata 7 hari terakhir"
                  : "Rata-rata hari ini"
              }
              icon={Wallet}
              iconTone="secondary"
            />
            <KpiCard
              label="7 Hari"
              value={data.week.totals.grossOrderValue}
              format={formatCurrency}
              helper={`${data.week.totals.orderCount} total pesanan`}
              badge={growthBadge(
                data.week.totals.grossOrderValue,
                data.prevWeek.totals.grossOrderValue,
              )}
            />
          </>
        ) : (
          <>
            <KpiCard
              label="Pesanan Hari Ini"
              value={today.totals.orderCount}
              format={counted("pesanan")}
              helper={`${completed} selesai · ${inProgress} sedang diproses`}
              icon={ReceiptText}
              iconTone="primary"
            />
            <KpiCard
              label="Antrean Dapur"
              value={inKitchen}
              format={counted("pesanan")}
              helper={`${preparing} dimasak · ${ready} siap diantar`}
              badge={inKitchen > 0 ? <Pill tone="warning">Aktif</Pill> : null}
            />
            <KpiCard
              label="Menunggu Kasir"
              value={awaitingCashier}
              format={counted("tagihan")}
              helper="Perlu konfirmasi pembayaran"
              icon={Banknote}
              iconTone="secondary"
            />
            <KpiCard
              label="Kas Tunai Shift Ini"
              value={cashTransactions}
              format={counted("transaksi")}
              helper="Transaksi tunai untuk rekonsiliasi"
              icon={Wallet}
              iconTone="success"
            />
          </>
        )}
      </motion.section>

      <motion.section
        aria-label="Grafik Penjualan dan Metode Pembayaran"
        variants={fadeSlideUpGroup()}
        className="grid grid-cols-1 items-stretch gap-gutter-lg xl:grid-cols-12"
      >
        <TrendCard
          className="xl:col-span-8"
          days={days}
          hourly={data.week.hourly}
          showsRevenue={showsRevenue}
        />
        <PaymentCard
          className="xl:col-span-4"
          overview={periodData}
          period={period}
          showsRevenue={showsRevenue}
        />
      </motion.section>

      <motion.section
        aria-label="Menu Terlaris dan Jam Ramai"
        variants={fadeSlideUpGroup()}
        className="grid grid-cols-1 items-stretch gap-gutter-lg lg:grid-cols-12"
      >
        <TopItemsCard
          className="lg:col-span-7"
          overview={periodData}
          period={period}
          showsRevenue={showsRevenue}
        />
        <PeaksCard
          className="lg:col-span-5"
          overview={periodData}
          period={period}
          showsRevenue={showsRevenue}
        />
      </motion.section>
    </motion.div>
  );
}

/**
 * Growth against the previous day, or nothing at all when yesterday had no
 * takings — a percentage of zero is not a measurement.
 */
function growthBadge(current: number, previous: number): React.ReactNode {
  if (previous <= 0) return null;
  const percent = ((current - previous) / previous) * 100;
  return (
    <Pill tone={percent >= 0 ? "success" : "error"}>
      {`${percent >= 0 ? "+" : "−"}${Math.abs(percent)
        .toFixed(1)
        .replace(".", ",")}%`}
    </Pill>
  );
}

function KpiCard({
  label,
  value,
  format,
  helper,
  badge,
  icon: Icon,
  iconTone = "primary",
}: {
  label: string;
  value: number;
  /** Writes the figure: rupiah, or a count with the unit the card states. */
  format: (value: number) => string;
  helper: string;
  badge?: React.ReactNode;
  icon?: LucideIcon;
  iconTone?: IconTone;
}) {
  return (
    <motion.article
      variants={fadeSlideUp}
      {...cardHover}
      className="flex h-full flex-col justify-between gap-gutter-md rounded-xl border border-border/20 bg-card p-gutter-md shadow-sm sm:p-gutter-lg"
    >
      <div className="flex items-center justify-between gap-gutter-sm">
        <span className="text-label-md text-muted-foreground">{label}</span>
        {badge ? (
          <motion.span variants={popIn} className="flex shrink-0 items-center">
            {badge}
          </motion.span>
        ) : Icon ? (
          <span
            className={cn(
              "flex size-8 shrink-0 items-center justify-center rounded-full",
              ICON_TONES[iconTone],
            )}
          >
            <Icon className="size-4" aria-hidden />
          </span>
        ) : null}
      </div>
      <div className="flex flex-col gap-gutter-xs">
        <p className="text-headline-md text-foreground tabular-nums sm:text-headline-lg">
          <AnimatedNumber value={value} format={format} />
        </p>
        <p className="text-body-sm text-muted-foreground tabular-nums">
          {helper}
        </p>
      </div>
    </motion.article>
  );
}

/** A two-option segmented pill; the active option carries the tonal emphasis. */
function Toggle<T extends string>({
  label,
  value,
  options,
  onChange,
  className,
}: {
  label: string;
  value: T;
  options: { value: T; label: string }[];
  onChange: (value: T) => void;
  className?: string;
}) {
  // One indicator per switch, so the two toggles on the page never share a
  // highlight and the pill slides between whichever pair it belongs to.
  const indicatorId = useId();

  return (
    <div
      role="group"
      aria-label={label}
      className={cn(
        "inline-flex shrink-0 items-center rounded-full bg-secondary p-1",
        className,
      )}
    >
      {options.map((option) => {
        const active = option.value === value;
        return (
          <button
            key={option.value}
            type="button"
            aria-pressed={active}
            onClick={() => onChange(option.value)}
            className={cn(
              "relative isolate grow rounded-full px-gutter-md py-1.5 text-label-md transition-colors ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
              active
                ? "text-primary"
                : "text-muted-foreground hover:text-foreground",
            )}
          >
            {active ? (
              <motion.span
                layoutId={indicatorId}
                transition={{ duration: 0.25, ease: ENTER_EASE }}
                className="absolute inset-0 -z-10 rounded-full bg-card shadow-sm"
              />
            ) : null}
            {option.label}
          </button>
        );
      })}
    </div>
  );
}

function TrendCard({
  days,
  hourly,
  showsRevenue,
  className,
}: {
  days: ReportsOverviewDay[];
  hourly: ReportsOverviewHour[];
  showsRevenue: boolean;
  className?: string;
}) {
  const [metric, setMetric] = useState<"revenue" | "orders">("revenue");
  const [selectedDate, setSelectedDate] = useState<string | null>(null);

  // Staff read volume; only the owner may switch the bars to rupiah.
  const activeMetric = showsRevenue ? metric : "orders";
  const amountOf = (day: ReportsOverviewDay) =>
    activeMetric === "revenue" ? day.grossOrderValue : day.orderCount;

  const max = days.reduce((peak, day) => Math.max(peak, amountOf(day)), 0);
  const todayDate = days[days.length - 1]?.date;
  const selected =
    days.find((day) => day.date === selectedDate) ?? days[days.length - 1];
  const rush = rushWindow(hourly, selected.date);

  return (
    <motion.article
      variants={fadeSlideUp}
      {...cardHover}
      className={cn(
        "flex h-full flex-col justify-between gap-gutter-lg rounded-xl border border-border/20 bg-card p-gutter-lg shadow-sm",
        className,
      )}
    >
      <header className="flex items-start justify-between gap-gutter-md">
        <div className="flex min-w-0 flex-col gap-gutter-xs">
          <h2 className="text-headline-md text-foreground">
            {showsRevenue ? "Tren 7 Hari Terakhir" : "Volume Pesanan 7 Hari"}
          </h2>
          <p className="text-body-sm text-muted-foreground">
            {showsRevenue
              ? "Klik hari untuk melihat detail."
              : "Jumlah pesanan masuk per hari tanpa nominal pendapatan."}
          </p>
        </div>

        {showsRevenue ? (
          <Toggle
            label="Metrik grafik"
            value={metric}
            options={[
              { value: "revenue", label: "Omzet" },
              { value: "orders", label: "Pesanan" },
            ]}
            onChange={setMetric}
          />
        ) : null}
      </header>

      {/* Each column arrives as one step of the sweep, and its own label, bar
          and weekday follow inside it. */}
      <motion.div
        role="group"
        aria-label="Grafik batang 7 hari terakhir"
        variants={staggerGroup(BAR_STAGGER)}
        className="grid grid-cols-7 gap-gutter-sm"
      >
        {days.map((day) => {
          const amount = amountOf(day);
          const isSelected = day.date === selected.date;
          const isToday = day.date === todayDate;

          // Zero days draw no bar, so a flat week never reads as a full one.
          const height =
            max === 0 || amount === 0
              ? 0
              : Math.max(8, Math.round((amount / max) * 100));

          return (
            <motion.button
              key={day.date}
              type="button"
              aria-pressed={isSelected}
              aria-label={
                showsRevenue && activeMetric === "revenue"
                  ? `${shortDate(day.date)}: ${formatCurrency(amount)}, ${day.orderCount} pesanan`
                  : `${shortDate(day.date)}: ${day.orderCount} pesanan`
              }
              onClick={() => setSelectedDate(day.date)}
              variants={staggerGroup(BAR_STAGGER)}
              className="grid min-h-48 grid-rows-[auto_1fr_auto] items-center justify-items-center gap-gutter-xs outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
            >
              {/* Every day's figure sits on one line so the bars share a
                  baseline instead of each label riding its own bar. */}
              <motion.span
                variants={fadeSlideUp}
                className="text-label-sm text-muted-foreground tabular-nums"
              >
                {barLabel(day, activeMetric)}
              </motion.span>
              <span className="flex h-full w-full max-w-12 items-end justify-center">
                {/* Grown from the baseline: the height stays the one the data
                    calculated, only its scale changes. */}
                <motion.span
                  variants={growFromBottom}
                  className={cn(
                    "w-full origin-bottom rounded-t-lg transition-colors",
                    isSelected
                      ? "bg-primary"
                      : isToday
                        ? "bg-primary/70"
                        : "bg-primary-container",
                  )}
                  style={{ height: `${height}%` }}
                />
              </span>
              <motion.span
                variants={fadeSlideUp}
                className={cn(
                  "text-label-sm tabular-nums transition-colors",
                  isSelected ? "text-primary" : "text-muted-foreground",
                )}
              >
                {isToday ? "Hari" : weekday(day.date)}
              </motion.span>
            </motion.button>
          );
        })}
      </motion.div>

      <AnimatePresence mode="wait" initial={false}>
        <motion.div
          key={selected.date}
          initial={{ opacity: 0, y: 8 }}
          animate={{ opacity: 1, y: 0 }}
          exit={{ opacity: 0, y: -8 }}
          transition={{ duration: 0.22, ease: ENTER_EASE }}
          className="flex flex-col gap-gutter-xs rounded-lg bg-background px-gutter-md py-gutter-sm"
        >
          <div className="flex items-center justify-between gap-gutter-md">
            <span className="flex min-w-0 items-center gap-gutter-sm text-title-md text-foreground">
              <span
                className="size-2.5 shrink-0 rounded-full bg-primary"
                aria-hidden
              />
              <span className="truncate">
                {selected.date === todayDate
                  ? `Hari Ini (${shortDate(selected.date)})`
                  : shortDate(selected.date)}
              </span>
            </span>
            {showsRevenue ? (
              <span className="shrink-0 text-title-md text-primary tabular-nums">
                {formatCurrency(selected.grossOrderValue)}
              </span>
            ) : null}
          </div>
          <div className="flex items-center justify-between gap-gutter-md text-body-sm text-muted-foreground tabular-nums">
            <span>{selected.orderCount} pesanan</span>
            {rush ? <span>Ramai: {rush}</span> : null}
          </div>
        </motion.div>
      </AnimatePresence>
    </motion.article>
  );
}

function barLabel(
  day: ReportsOverviewDay,
  metric: "revenue" | "orders",
): string {
  if (metric === "orders") return `${day.orderCount} ord`;
  const millions = (day.grossOrderValue / 1_000_000)
    .toFixed(1)
    .replace(".", ",");
  return `${millions}jt`;
}

function PaymentCard({
  overview,
  period,
  showsRevenue,
  className,
}: {
  overview: ReportsOverview;
  period: Period;
  showsRevenue: boolean;
  className?: string;
}) {
  const { paymentMethods } = overview;
  const totalAmount = paymentMethods.reduce(
    (total, method) => total + method.amount,
    0,
  );
  const totalCount = paymentMethods.reduce(
    (total, method) => total + method.count,
    0,
  );

  return (
    <motion.article
      variants={fadeSlideUp}
      {...cardHover}
      className={cn(
        "flex h-full flex-col justify-between gap-gutter-lg rounded-xl border border-border/20 bg-card p-gutter-lg shadow-sm",
        className,
      )}
    >
      <header className="flex items-start justify-between gap-gutter-sm">
        <div className="flex flex-col gap-gutter-xs">
          <h2 className="text-headline-md text-foreground">
            {showsRevenue ? "Metode Pembayaran" : "Transaksi Hari Ini"}
          </h2>
          <p className="text-body-sm text-muted-foreground">
            {showsRevenue
              ? `Periode: ${PERIOD_LABELS[period]}`
              : "Periode: Shift Hari Ini"}
          </p>
        </div>
        <Wallet className="size-5 shrink-0 text-muted-foreground" aria-hidden />
      </header>

      {paymentMethods.length === 0 ? (
        <EmptyNote text="Belum ada pembayaran tercatat pada periode ini." />
      ) : (
        <motion.ul
          variants={staggerGroup(0.07)}
          className="flex flex-col gap-gutter-md"
        >
          {paymentMethods.map((method) => {
            // Staff size the bars by transaction count, the owner by rupiah.
            const share =
              showsRevenue && totalAmount > 0
                ? (method.amount / totalAmount) * 100
                : totalCount > 0
                  ? (method.count / totalCount) * 100
                  : 0;

            return (
              <motion.li
                key={method.method}
                variants={fadeSlideUp}
                className="flex flex-col gap-gutter-xs"
              >
                <div className="flex items-center justify-between gap-gutter-sm">
                  <span className="text-title-md text-foreground">
                    {REPORT_PAYMENT_METHOD_LABELS[method.method]}
                  </span>
                  <span className="text-label-md text-foreground tabular-nums">
                    {showsRevenue ? (
                      <AnimatedNumber
                        value={method.amount}
                        format={formatCurrency}
                      />
                    ) : (
                      <AnimatedNumber
                        value={method.count}
                        format={counted("transaksi")}
                      />
                    )}
                  </span>
                </div>
                <div className="h-2 w-full overflow-hidden rounded-full bg-muted">
                  <motion.div
                    variants={growFromLeft}
                    className={cn(
                      "h-full origin-left rounded-full",
                      METHOD_BARS[method.method],
                    )}
                    style={{ width: `${Math.round(share)}%` }}
                  />
                </div>
                <div className="flex items-center justify-between text-body-sm text-muted-foreground tabular-nums">
                  <span>
                    {showsRevenue
                      ? `${method.count} transaksi`
                      : "Porsi transaksi"}
                  </span>
                  <span>
                    <AnimatedNumber value={share} format={sharePercent} />
                  </span>
                </div>
              </motion.li>
            );
          })}
        </motion.ul>
      )}

      <div className="flex items-center justify-between border-t border-border/30 pt-gutter-sm">
        <span className="text-label-md text-muted-foreground">
          {showsRevenue ? "Total Tercatat" : "Total Transaksi"}
        </span>
        <span className="text-title-md text-foreground tabular-nums">
          {showsRevenue ? (
            <AnimatedNumber value={totalAmount} format={formatCurrency} />
          ) : (
            <AnimatedNumber value={totalCount} format={counted("transaksi")} />
          )}
        </span>
      </div>
    </motion.article>
  );
}

function TopItemsCard({
  overview,
  period,
  showsRevenue,
  className,
}: {
  overview: ReportsOverview;
  period: Period;
  showsRevenue: boolean;
  className?: string;
}) {
  const { topItems } = overview;
  const revenue = overview.totals.grossOrderValue;

  return (
    <motion.article
      variants={fadeSlideUp}
      {...cardHover}
      className={cn(
        "flex h-full flex-col gap-gutter-md rounded-xl border border-border/20 bg-card p-gutter-lg shadow-sm",
        className,
      )}
    >
      <header className="flex items-start justify-between gap-gutter-sm">
        <div className="flex flex-col gap-gutter-xs">
          <h2 className="text-headline-md text-foreground">Menu Terlaris</h2>
          <p className="text-body-sm text-muted-foreground">
            Urutan berdasarkan porsi terjual · {PERIOD_LABELS[period]}
          </p>
        </div>
        <Link
          href="/dashboard/menu"
          className="inline-flex shrink-0 items-center gap-1 rounded-full bg-background px-gutter-md py-1.5 text-label-sm text-primary transition-opacity ease-state-change outline-none focus-visible:ring-3 focus-visible:ring-ring/50 active:opacity-70"
        >
          Kelola Menu
          <ArrowRight className="size-3.5" aria-hidden />
        </Link>
      </header>

      {topItems.length === 0 ? (
        <EmptyNote text="Belum ada menu terjual pada periode ini." />
      ) : (
        <motion.ol
          variants={staggerGroup(0.06)}
          className="flex flex-col divide-y divide-border/30"
        >
          {topItems.map((item, index) => (
            <motion.li
              key={item.name}
              variants={fadeSlideUp}
              className="group flex items-center justify-between gap-gutter-md py-gutter-sm first:pt-0 last:pb-0"
            >
              <div className="flex min-w-0 items-center gap-gutter-md">
                <span className="w-5 shrink-0 text-label-md text-muted-foreground tabular-nums transition-colors group-hover:text-primary">
                  {index + 1}.
                </span>
                <div className="flex min-w-0 flex-col">
                  <span className="truncate text-title-md text-foreground">
                    {item.name}
                  </span>
                  <span className="text-body-sm text-muted-foreground tabular-nums">
                    {showsRevenue && revenue > 0
                      ? `${item.quantity} porsi · ${Math.round(
                          (item.amount / revenue) * 100,
                        )}% kontribusi`
                      : `${item.quantity} porsi hari ini`}
                  </span>
                </div>
              </div>
              {showsRevenue ? (
                <span className="shrink-0 text-label-lg text-foreground tabular-nums">
                  <AnimatedNumber value={item.amount} format={formatCurrency} />
                </span>
              ) : null}
            </motion.li>
          ))}
        </motion.ol>
      )}
    </motion.article>
  );
}

function PeaksCard({
  overview,
  period,
  showsRevenue,
  className,
}: {
  overview: ReportsOverview;
  period: Period;
  showsRevenue: boolean;
  className?: string;
}) {
  const sessions = SESSIONS.map((session) => {
    const buckets = overview.hourly.filter(
      (row) => row.hour >= session.from && row.hour <= session.to,
    );
    return {
      ...session,
      orders: buckets.reduce((total, row) => total + row.orderCount, 0),
      amount: buckets.reduce((total, row) => total + row.grossOrderValue, 0),
    };
  });
  const total = sessions.reduce((sum, session) => sum + session.orders, 0);
  // Bars are scaled to the busiest session rather than to the period total, so
  // the peak fills the track and the rest read against it.
  const busiest = sessions.reduce(
    (most, session) =>
      Math.max(most, showsRevenue ? session.amount : session.orders),
    0,
  );

  return (
    <motion.article
      variants={fadeSlideUp}
      {...cardHover}
      className={cn(
        "flex h-full flex-col gap-gutter-lg rounded-xl border border-border/20 bg-card p-gutter-lg shadow-sm",
        className,
      )}
    >
      <div className="flex flex-col gap-gutter-xs">
        <h2 className="text-headline-md text-foreground">
          Distribusi Jam Ramai
        </h2>
        <p className="text-body-sm text-muted-foreground">
          Aktivitas pesanan per sesi waktu · {PERIOD_LABELS[period]}
        </p>
      </div>

      {total === 0 ? (
        <EmptyNote text="Belum ada pesanan pada periode ini." />
      ) : (
        <motion.ul
          variants={staggerGroup(0.08)}
          className="flex flex-col gap-gutter-sm"
        >
          {sessions.map((session) => {
            const value = showsRevenue ? session.amount : session.orders;
            const width = busiest > 0 ? (value / busiest) * 100 : 0;
            const isPeak = value > 0 && value === busiest;

            return (
              <motion.li
                key={session.label}
                variants={fadeSlideUp}
                className="flex flex-col gap-gutter-xs rounded-lg bg-background p-gutter-md"
              >
                <div className="flex items-center justify-between gap-gutter-sm">
                  <div className="flex items-center gap-gutter-xs">
                    <span className="text-title-md text-foreground tabular-nums">
                      {session.label} · {session.window}
                    </span>
                    {/* The badge follows the data: it pops in on whichever
                        session takes the peak, and out when the period moves
                        the peak elsewhere. */}
                    <AnimatePresence initial={false}>
                      {isPeak ? (
                        <motion.span
                          key="puncak"
                          initial={{ opacity: 0, scale: 0.8 }}
                          animate={{ opacity: 1, scale: 1 }}
                          exit={{ opacity: 0, scale: 0.8 }}
                          transition={{ duration: 0.25, ease: ENTER_EASE }}
                          className="flex shrink-0 items-center"
                        >
                          <Pill tone="tonal">Puncak</Pill>
                        </motion.span>
                      ) : null}
                    </AnimatePresence>
                  </div>
                  <span className="text-label-md text-foreground tabular-nums">
                    {showsRevenue ? (
                      <AnimatedNumber
                        value={session.amount}
                        format={formatCurrency}
                      />
                    ) : (
                      <AnimatedNumber
                        value={total > 0 ? (session.orders / total) * 100 : 0}
                        format={sharePercent}
                      />
                    )}
                  </span>
                </div>
                <div className="h-2 w-full overflow-hidden rounded-full bg-muted">
                  <motion.div
                    variants={growFromLeft}
                    className={cn(
                      "h-full origin-left rounded-full",
                      isPeak ? "bg-primary" : "bg-primary-container",
                    )}
                    style={{ width: `${Math.round(width)}%` }}
                  />
                </div>
                <span className="text-body-sm text-muted-foreground tabular-nums">
                  <AnimatedNumber
                    value={session.orders}
                    format={counted("pesanan")}
                  />
                </span>
              </motion.li>
            );
          })}
        </motion.ul>
      )}
    </motion.article>
  );
}

function EmptyNote({ text }: { text: string }) {
  return (
    <p className="rounded-lg bg-background px-gutter-md py-gutter-lg text-center text-body-sm text-muted-foreground">
      {text}
    </p>
  );
}

function OverviewSkeleton() {
  return (
    <>
      <div className="grid grid-cols-2 items-stretch gap-gutter-md xl:grid-cols-4">
        {[0, 1, 2, 3].map((key) => (
          <Skeleton key={key} className="h-28 rounded-xl" />
        ))}
      </div>
      <div className="grid grid-cols-1 items-stretch gap-gutter-lg xl:grid-cols-12">
        <Skeleton className="h-80 rounded-xl xl:col-span-8" />
        <Skeleton className="h-80 rounded-xl xl:col-span-4" />
      </div>
      <div className="grid grid-cols-1 items-stretch gap-gutter-lg lg:grid-cols-12">
        <Skeleton className="h-64 rounded-xl lg:col-span-7" />
        <Skeleton className="h-64 rounded-xl lg:col-span-5" />
      </div>
    </>
  );
}

function NoTenantState({ isPlatformAdmin }: { isPlatformAdmin: boolean }) {
  return (
    <section className="flex flex-col gap-gutter-sm">
      <h2 className="px-gutter-xs text-label-md tracking-wide text-muted-foreground uppercase">
        Tidak ada tenant aktif
      </h2>
      <p className="rounded-md bg-card p-gutter-lg text-body-md text-muted-foreground shadow-sm">
        {isPlatformAdmin
          ? "Anda masuk sebagai platform admin tanpa keanggotaan tenant. Operasi tingkat platform dijalankan melalui API platform."
          : "Akun Anda belum terhubung ke tenant mana pun. Hubungi owner tenant untuk mendapatkan akses."}
      </p>
    </section>
  );
}
