/** Display helpers. Timestamps travel as UTC ISO strings (PRD.md business rule 11). */

const ID_DATE = new Intl.DateTimeFormat("id-ID", { dateStyle: "medium" });

const ID_TIME = new Intl.DateTimeFormat("id-ID", {
  hour: "2-digit",
  minute: "2-digit",
});

const IDR = new Intl.NumberFormat("id-ID", {
  style: "currency",
  currency: "IDR",
  maximumFractionDigits: 0,
});

export function formatDate(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : ID_DATE.format(date);
}

/** Formats an integer IDR amount (price_amount is always whole rupiah). */
export function formatCurrency(amount: number): string {
  return IDR.format(amount);
}

const AMOUNT_GROUPING = new Intl.NumberFormat("id-ID", {
  maximumFractionDigits: 0,
});

/**
 * Groups an amount for a currency text field ("10000" → "10.000"). Non-digits
 * are dropped rather than rejected, so the field accepts what someone types —
 * or pastes — and the API still receives a whole-rupiah integer.
 */
export function formatAmountInput(value: string): string {
  const digits = value.replace(/\D/g, "");
  return digits === ""
    ? ""
    : AMOUNT_GROUPING.format(Number.parseInt(digits, 10));
}

/** Reads a grouped text field back to an integer; `null` while it is empty. */
export function parseAmountInput(value: string): number | null {
  const digits = value.replace(/\D/g, "");
  return digits === "" ? null : Number.parseInt(digits, 10);
}

/**
 * Customer-facing table indicator (UNIFIED §5), e.g. "Table 01 · Food Court
 * XYZ". The table comes first because it is what the guest identifies with, and
 * it stays visible for the whole dining session.
 */
export function formatTableLocation(
  table: { name: string },
  location: { label: string },
): string {
  return `${table.name} · ${location.label}`;
}

/**
 * Time of day (e.g. "11.42") for places that already imply today, such as an
 * order card's subtitle, where the full date would crowd the line.
 */
export function formatTime(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : ID_TIME.format(date);
}

export function formatDateTime(value: string, timeZone?: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "—";

  try {
    return new Intl.DateTimeFormat("id-ID", {
      dateStyle: "medium",
      timeStyle: "short",
      timeZone,
    }).format(date);
  } catch {
    return ID_DATE.format(date);
  }
}
